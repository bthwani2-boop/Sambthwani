package inventory

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

// Admission commands are internal, owner-local operations. Actor must already
// be verified for the current Store and applicable admission privilege.
// No external endpoint or actual Identity verification is implied.
type admissionRequest struct {
	storeID, operationID, actorID string
}

type itemIntent struct {
	ItemID, CanonicalUnit string
	Increment, Limit      int64
	Units                 map[string]Scale
}

type locationIntent struct{ LocationID string }

type openStockIntent struct{ StockID, ItemID, LocationID string }

func validMeasureName(s string) bool {
	return len(s) > 0 && len(s) <= 128 && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

// canonicalItemIntent uses the existing exact measure policy validator.
// The canonical unit is implicit 1:1 and is never copied into inventory_unit.
// A nil/empty alternate-unit set represents the same intent.
func canonicalItemIntent(i itemIntent) (itemIntent, error) {
	if !store.ValidID(i.ItemID) || !validMeasureName(i.CanonicalUnit) || len(i.Units) > 64 {
		return itemIntent{}, ErrPolicy
	}
	units := make(map[string]Scale, len(i.Units)+1)
	units[i.CanonicalUnit] = Scale{Numerator: 1, Denominator: 1}
	alternate := make(map[string]Scale, len(i.Units))
	for name, scale := range i.Units {
		if !validMeasureName(name) || name == i.CanonicalUnit {
			return itemIntent{}, ErrPolicy
		}
		units[name] = scale
		alternate[name] = scale
	}
	p := MeasurePolicy{CanonicalUnit: i.CanonicalUnit, Increment: i.Increment, Limit: i.Limit, Units: units}
	if err := p.validate(); err != nil {
		return itemIntent{}, err
	}
	i.Units = alternate
	return i, nil
}

func admissionConflict() reservationResult { return reject("identity_conflict") }

// admitIdentity shares the existing operation record and commit boundary.
// The exclusive Store lock serializes identity creation with the existing
// catalogue, stock and local ownership writers. No independent stock engine.
func admitIdentity(ctx context.Context, conn *pgx.Conn, r admissionRequest, kind string, intent any,
	decide func(pgx.Tx) (reservationResult, error), write func(pgx.Tx) error) (reservationResult, error) {
	if !store.ValidID(r.operationID) {
		return reservationResult{}, ErrDemand
	}
	payload, err := json.Marshal(intent)
	if err != nil {
		return reservationResult{}, err
	}
	tx, err := store.BeginExclusiveOwner(ctx, conn, r.storeID, r.actorID)
	if err != nil {
		return reservationResult{}, err
	}
	defer rollback(tx)
	result, err := decide(tx)
	if err != nil {
		return reservationResult{}, err
	}
	result, fresh, err := recordOutcome(ctx, tx, r.storeID, r.operationID, r.actorID, kind, payload, result, nil, nil)
	if err != nil || !fresh {
		return result, err
	}
	if result.Outcome == "committed" {
		if err = write(tx); err != nil {
			return reservationResult{}, err
		}
	}
	return commitOperation(ctx, tx, result)
}

func exists(ctx context.Context, tx pgx.Tx, sql string, args ...any) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, sql, args...).Scan(&found)
	return found, err
}

// createItem admits a stable physical item and its initial exact measure
// policy. No price, quantity, stock location or unit policy update is created.
func createItem(ctx context.Context, conn *pgx.Conn, r admissionRequest, i itemIntent) (reservationResult, error) {
	i, err := canonicalItemIntent(i)
	if err != nil {
		return reservationResult{}, err
	}
	return admitIdentity(ctx, conn, r, "create_item", i, func(tx pgx.Tx) (reservationResult, error) {
		found, err := exists(ctx, tx, "SELECT EXISTS(SELECT 1 FROM dsh.inventory_item WHERE store_id=$1 AND id=$2)", r.storeID, i.ItemID)
		if err != nil {
			return reservationResult{}, err
		}
		if found {
			return admissionConflict(), nil
		}
		return reservationResult{Outcome: "committed"}, nil
	}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO dsh.inventory_item(store_id,id,canonical_unit,increment,quantity_limit) VALUES($1,$2,$3,$4,$5)", r.storeID, i.ItemID, i.CanonicalUnit, i.Increment, i.Limit)
		if err != nil {
			return err
		}
		for name, scale := range i.Units {
			_, err = tx.Exec(ctx, "INSERT INTO dsh.inventory_unit(store_id,item_id,canonical_unit,unit,numerator,denominator) VALUES($1,$2,$3,$4,$5,$6)", r.storeID, i.ItemID, i.CanonicalUnit, name, scale.Numerator, scale.Denominator)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// createLocation creates only the Store-local stock location identity.
// It does not admit geography, a warehouse address or delivery eligibility.
func createLocation(ctx context.Context, conn *pgx.Conn, r admissionRequest, i locationIntent) (reservationResult, error) {
	if !store.ValidID(i.LocationID) {
		return reservationResult{}, ErrDemand
	}
	return admitIdentity(ctx, conn, r, "create_location", i, func(tx pgx.Tx) (reservationResult, error) {
		found, err := exists(ctx, tx, "SELECT EXISTS(SELECT 1 FROM dsh.stock_location WHERE store_id=$1 AND id=$2)", r.storeID, i.LocationID)
		if err != nil {
			return reservationResult{}, err
		}
		if found {
			return admissionConflict(), nil
		}
		return reservationResult{Outcome: "committed"}, nil
	}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO dsh.stock_location(store_id,id) VALUES($1,$2)", r.storeID, i.LocationID)
		return err
	})
}

// openStock creates one initially empty stock identity for the existing
// item/location pair. Receipt and correction remain the only initial
// quantity writers and retain their existing attributed stock effects.
func openStock(ctx context.Context, conn *pgx.Conn, r admissionRequest, i openStockIntent) (reservationResult, error) {
	if !store.ValidID(i.StockID) || !store.ValidID(i.ItemID) || !store.ValidID(i.LocationID) {
		return reservationResult{}, ErrDemand
	}
	return admitIdentity(ctx, conn, r, "open_stock", i, func(tx pgx.Tx) (reservationResult, error) {
		found, err := exists(ctx, tx, `SELECT EXISTS(SELECT 1 FROM dsh.inventory_item WHERE store_id=$1 AND id=$2)
			AND EXISTS(SELECT 1 FROM dsh.stock_location WHERE store_id=$1 AND id=$3)`, r.storeID, i.ItemID, i.LocationID)
		if err != nil {
			return reservationResult{}, err
		}
		if !found {
			return reject("reference_unavailable"), nil
		}
		found, err = exists(ctx, tx, "SELECT EXISTS(SELECT 1 FROM dsh.stock WHERE store_id=$1 AND (id=$2 OR (item_id=$3 AND location_id=$4)))", r.storeID, i.StockID, i.ItemID, i.LocationID)
		if err != nil {
			return reservationResult{}, err
		}
		if found {
			return admissionConflict(), nil
		}
		return reservationResult{Outcome: "committed"}, nil
	}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO dsh.stock(store_id,id,item_id,location_id) VALUES($1,$2,$3,$4)", r.storeID, i.StockID, i.ItemID, i.LocationID)
		return err
	})
}
