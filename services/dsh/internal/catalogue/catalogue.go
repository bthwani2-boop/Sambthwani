// Package catalogue owns draft catalogue commands within DSH.
package catalogue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

var (
	ErrInput          = errors.New("invalid catalogue intent")
	ErrConflict       = errors.New("catalogue operation identity conflicts")
	ErrOutcomeUnknown = errors.New("catalogue operation outcome unknown")
)

type Result struct{ Outcome, Reason string }

type ProductIntent struct{ ProductID, Name, VariantID, VariantName string }
type VariantIntent struct{ ProductID, VariantID, Name string }
type OfferIntent struct{ OfferID, VariantID, SKU, StockMode, ItemID string }

func textValid(s string, limit int) bool {
	return len(s) > 0 && len(s) <= limit && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func conflict() Result    { return Result{Outcome: "rejected", Reason: "identity_conflict"} }
func unavailable() Result { return Result{Outcome: "rejected", Reason: "reference_unavailable"} }
func committed() Result   { return Result{Outcome: "committed"} }

// OperationOutcome is the original recorded decision, not current catalogue state.
type OperationOutcome struct {
	Kind   string
	Result Result
}

var ErrOutcomeUnavailable = errors.New("catalogue operation outcome unavailable")

// ReadOutcome reconciles without repeating a catalogue or price command.
// Caller must verify current Identity disclosure privilege; current local
// Store ownership and original actor must both match. Absence is unresolved.
func ReadOutcome(ctx context.Context, conn *pgx.Conn, storeID, actor, op string) (OperationOutcome, error) {
	if !store.ValidID(op) {
		return OperationOutcome{}, ErrInput
	}
	tx, err := store.BeginOwner(ctx, conn, storeID, actor)
	if err != nil {
		return OperationOutcome{}, err
	}
	defer rollback(tx)
	var o OperationOutcome
	err = tx.QueryRow(ctx, `SELECT kind,outcome,coalesce(reason,'') FROM dsh.catalogue_operation
 WHERE store_id=$1 AND id=$2 AND actor_person_id=$3`, storeID, op, actor).Scan(&o.Kind, &o.Result.Outcome, &o.Result.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return OperationOutcome{}, ErrOutcomeUnavailable
	}
	if err != nil {
		return OperationOutcome{}, err
	}
	return o, nil
}

// execute serializes catalogue writers through the canonical Store owner
// row, before checking or claiming the operation identity. A native savepoint
// rolls back all draft mutations on definitive business rejection; the
// outer transaction persists the rejection. No other owner writes these rows.
// Actor must already be verified by the future Identity integration.
func execute(ctx context.Context, conn *pgx.Conn, storeID, actor, op, kind string, intent any, change func(pgx.Tx) (Result, error)) (Result, error) {
	if !store.ValidID(op) {
		return Result{}, ErrInput
	}
	payload, err := json.Marshal(intent)
	if err != nil {
		return Result{}, err
	}
	tx, err := store.BeginExclusiveOwner(ctx, conn, storeID, actor)
	if err != nil {
		return Result{}, err
	}
	defer rollback(tx)
	var same bool
	var result Result
	err = tx.QueryRow(ctx, `SELECT actor_person_id=$3 AND kind=$4 AND intent=$5::jsonb,outcome,coalesce(reason,'')
		FROM dsh.catalogue_operation WHERE store_id=$1 AND id=$2`, storeID, op, actor, kind, string(payload)).Scan(&same, &result.Outcome, &result.Reason)
	if err == nil {
		if !same {
			return Result{}, ErrConflict
		}
		return result, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, err
	}
	work, err := tx.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer rollback(work)
	result, err = change(work)
	if err != nil {
		return Result{}, err
	}
	switch result.Outcome {
	case "committed":
		err = work.Commit(ctx)
	case "rejected":
		err = work.Rollback(ctx)
	default:
		return Result{}, errors.New("invalid catalogue decision")
	}
	if err != nil {
		return Result{}, err
	}
	var reason any
	if result.Reason != "" {
		reason = result.Reason
	}
	_, err = tx.Exec(ctx, `INSERT INTO dsh.catalogue_operation(store_id,id,actor_person_id,kind,intent,outcome,reason)
	VALUES($1,$2,$3,$4,$5::jsonb,$6,$7)`, storeID, op, actor, kind, string(payload), result.Outcome, reason)
	if err != nil {
		return Result{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
	}
	return result, nil
}

// CreatePrivateProduct atomically creates a product and its first variant.
// Shared identity creation is not a Merchant command.
func CreatePrivateProduct(ctx context.Context, conn *pgx.Conn, storeID, actor, op string, i ProductIntent) (Result, error) {
	if !store.ValidID(i.ProductID) || !store.ValidID(i.VariantID) || !textValid(i.Name, 256) || !textValid(i.VariantName, 256) {
		return Result{}, ErrInput
	}
	return execute(ctx, conn, storeID, actor, op, "create_private_product", i, func(tx pgx.Tx) (Result, error) {
		tag, err := tx.Exec(ctx, "INSERT INTO dsh.product(id,private_store_id,display_name) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", i.ProductID, storeID, i.Name)
		if err != nil {
			return Result{}, err
		}
		if tag.RowsAffected() == 0 {
			return conflict(), nil
		}
		return insertVariant(ctx, tx, storeID, i.ProductID, i.VariantID, i.VariantName)
	})
}

func insertVariant(ctx context.Context, tx pgx.Tx, scope, product, variant, name string) (Result, error) {
	tag, err := tx.Exec(ctx, "INSERT INTO dsh.variant(id,product_id,scope_key,display_name) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", variant, product, scope, name)
	if err != nil {
		return Result{}, err
	}
	if tag.RowsAffected() == 0 {
		return conflict(), nil
	}
	return committed(), nil
}

// AddPrivateVariant can extend only a product owned by this Store.
func AddPrivateVariant(ctx context.Context, conn *pgx.Conn, storeID, actor, op string, i VariantIntent) (Result, error) {
	if !store.ValidID(i.ProductID) || !store.ValidID(i.VariantID) || !textValid(i.Name, 256) {
		return Result{}, ErrInput
	}
	return execute(ctx, conn, storeID, actor, op, "add_private_variant", i, func(tx pgx.Tx) (Result, error) {
		var id string
		err := tx.QueryRow(ctx, "SELECT id::text FROM dsh.product WHERE id=$1 AND private_store_id=$2", i.ProductID, storeID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return unavailable(), nil
		}
		if err != nil {
			return Result{}, err
		}
		return insertVariant(ctx, tx, storeID, i.ProductID, i.VariantID, i.Name)
	})
}

// CreateOffer binds a draft to an existing eligible variant and, for finite
// stock, an existing owner-local item. It never creates inventory or a price.
func CreateOffer(ctx context.Context, conn *pgx.Conn, storeID, actor, op string, i OfferIntent) (Result, error) {
	if !store.ValidID(i.OfferID) || !store.ValidID(i.VariantID) || !textValid(i.SKU, 128) ||
		(i.StockMode != "finite" && i.StockMode != "availability_only") ||
		(i.StockMode == "finite" && !store.ValidID(i.ItemID)) ||
		(i.StockMode == "availability_only" && i.ItemID != "") {
		return Result{}, ErrInput
	}
	return execute(ctx, conn, storeID, actor, op, "create_offer", i, func(tx pgx.Tx) (Result, error) {
		var scope string
		err := tx.QueryRow(ctx, "SELECT scope_key FROM dsh.variant WHERE id=$1 AND (scope_key='shared' OR scope_key=$2)", i.VariantID, storeID).Scan(&scope)
		if errors.Is(err, pgx.ErrNoRows) {
			return unavailable(), nil
		}
		if err != nil {
			return Result{}, err
		}
		var item any
		if i.StockMode == "finite" {
			var id string
			err = tx.QueryRow(ctx, "SELECT id::text FROM dsh.inventory_item WHERE store_id=$1 AND id=$2", storeID, i.ItemID).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return unavailable(), nil
			}
			if err != nil {
				return Result{}, err
			}
			item = id
		}
		tag, err := tx.Exec(ctx, `INSERT INTO dsh.offer(store_id,id,variant_id,scope_key,sku,stock_mode,inventory_item_id)
		VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, storeID, i.OfferID, i.VariantID, scope, i.SKU, i.StockMode, item)
		if err != nil {
			return Result{}, err
		}
		if tag.RowsAffected() == 0 {
			return conflict(), nil
		}
		return committed(), nil
	})
}
