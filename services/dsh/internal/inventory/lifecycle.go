package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

// Adjustment quantities use the owner's canonical quanta. They are not
// unvalidated client input. Evidence is an attributable source reference,
// not proof that the future receiving/counting workflow is authorized.
type adjustmentIntent struct {
	StockID          string
	Units            int64
	ExpectedRevision int64
	Evidence         string
}
type adjustmentRequest struct {
	storeID, operationID, actorID, kind string
	intent                              adjustmentIntent
}

func boundedReference(s string) bool {
	return validID(s) && len(s) <= 256 && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func adjustStock(ctx context.Context, conn *pgx.Conn, r adjustmentRequest) (reservationResult, error) {
	i := r.intent
	if !store.ValidID(r.operationID) || !store.ValidID(i.StockID) || !boundedReference(i.Evidence) ||
		(r.kind != "receive" && r.kind != "correct") || i.Units < 0 ||
		(r.kind == "receive" && (i.Units == 0 || i.ExpectedRevision != 0)) ||
		(r.kind == "correct" && i.ExpectedRevision <= 0) {
		return reservationResult{}, ErrDemand
	}
	ref := operationRef{r.storeID, r.operationID, r.actorID}
	tx, prior, err := beginOperation(ctx, conn, ref, r.kind, false)
	if err != nil {
		return reservationResult{}, err
	}
	defer rollback(tx)
	if prior != nil {
		payload, e := json.Marshal(i)
		if e != nil {
			return reservationResult{}, e
		}
		return replay(ctx, tx, prior, payload)
	}
	s, err := lockStock(ctx, tx, r.storeID, i.StockID)
	if err != nil {
		return reservationResult{}, err
	}
	if i.Units > s.limit || i.Units%s.increment != 0 {
		return reservationResult{}, ErrPrecision
	}
	payload, err := json.Marshal(struct {
		Intent        any
		Unit          string
		PolicyVersion int64
	}{i, s.unit, s.policyVersion})
	if err != nil {
		return reservationResult{}, err
	}
	result := reservationResult{Outcome: "committed"}
	delta := i.Units
	if r.kind == "receive" {
		if i.Units > s.limit-s.onHand {
			result = reject("quantity_limit")
		}
	} else {
		delta = i.Units - s.onHand
		if i.ExpectedRevision != s.revision {
			result = reject("stale_stock")
		} else if delta == 0 {
			result = reject("no_change")
		}
	}
	if err = recordOutcome(ctx, tx, ref, r.kind, payload, result, nil, nil); err != nil {
		return reservationResult{}, err
	}
	if result.Outcome == "committed" {
		if err = applyEffect(ctx, tx, r.storeID, r.operationID, r.kind, i.StockID, s, delta, 0); err != nil {
			return reservationResult{}, err
		}
	}
	return commitOperation(ctx, tx, result)
}

// A hold transition binds its original reservation, canonical amount, and
// (for full relocation) explicit destination. Source is resolved under lock
// and retained by the stock effects. Partial relocation is not admitted.
type holdIntent struct {
	OperationID, LineID, Destination string
	Units                            int64
}
type holdRequest struct {
	storeID, operationID, actorID, kind string
	intent                              holdIntent
}

func transitionHold(ctx context.Context, conn *pgx.Conn, r holdRequest) (reservationResult, error) {
	i := r.intent
	if !store.ValidID(r.operationID) || !store.ValidID(i.OperationID) ||
		!validID(i.LineID) || len(i.LineID) > 128 || !utf8.ValidString(i.LineID) || strings.ContainsRune(i.LineID, 0) || i.Units <= 0 ||
		(r.kind != "release" && r.kind != "consume" && r.kind != "move") ||
		(r.kind == "move" && !store.ValidID(i.Destination)) ||
		(r.kind != "move" && i.Destination != "") {
		return reservationResult{}, ErrDemand
	}
	ref := operationRef{r.storeID, r.operationID, r.actorID}
	tx, prior, err := beginOperation(ctx, conn, ref, r.kind, false)
	if err != nil {
		return reservationResult{}, err
	}
	defer rollback(tx)
	if prior != nil {
		payload, e := json.Marshal(i)
		if e != nil {
			return reservationResult{}, e
		}
		return replay(ctx, tx, prior, payload)
	}
	var source string
	var remaining int64
	err = tx.QueryRow(ctx, `SELECT stock_id::text,remaining_units FROM dsh.reservation WHERE store_id=$1 AND operation_id=$2 AND line_id=$3 FOR UPDATE`, r.storeID, i.OperationID, i.LineID).Scan(&source, &remaining)
	if errors.Is(err, pgx.ErrNoRows) {
		return reservationResult{}, errStockReference
	}
	if err != nil {
		return reservationResult{}, err
	}
	ids := []string{source}
	if r.kind == "move" && source != i.Destination {
		ids = append(ids, i.Destination)
		slices.Sort(ids)
	}
	stocks := make(map[string]stockSnapshot, len(ids))
	for _, id := range ids {
		s, e := lockStock(ctx, tx, r.storeID, id)
		if e != nil {
			return reservationResult{}, e
		}
		stocks[id] = s
	}
	s := stocks[source]
	if i.Units > s.limit || i.Units%s.increment != 0 {
		return reservationResult{}, ErrPrecision
	}
	payload, err := json.Marshal(struct {
		Intent        any
		Unit          string
		PolicyVersion int64
	}{i, s.unit, s.policyVersion})
	if err != nil {
		return reservationResult{}, err
	}
	result := reservationResult{Outcome: "committed"}
	switch {
	case i.Units > remaining || (r.kind == "move" && i.Units != remaining):
		result = reject("hold_quantity")
	case s.reserved < remaining:
		return reservationResult{}, errors.New("reservation counter inconsistent")
	case r.kind == "consume" && s.onHand < i.Units:
		result = reject("insufficient_stock")
	case r.kind == "move":
		dest := stocks[i.Destination]
		if source == i.Destination || dest.itemID != s.itemID || dest.unit != s.unit {
			result = reject("destination_ineligible")
		} else if i.Units > dest.onHand-dest.reserved {
			result = reject("insufficient_stock")
		}
	}
	if err = recordOutcome(ctx, tx, ref, r.kind, payload, result, i.OperationID, i.LineID); err != nil {
		return reservationResult{}, err
	}
	if result.Outcome == "committed" {
		if r.kind == "move" {
			for _, id := range ids {
				delta := i.Units
				if id == source {
					delta = -delta
				}
				if err = applyEffect(ctx, tx, r.storeID, r.operationID, r.kind, id, stocks[id], 0, delta); err != nil {
					return reservationResult{}, err
				}
			}
			_, err = tx.Exec(ctx, `UPDATE dsh.reservation SET stock_id=$4 WHERE store_id=$1 AND operation_id=$2 AND line_id=$3`, r.storeID, i.OperationID, i.LineID, i.Destination)
		} else {
			onHandDelta := int64(0)
			if r.kind == "consume" {
				onHandDelta = -i.Units
			}
			if err = applyEffect(ctx, tx, r.storeID, r.operationID, r.kind, source, s, onHandDelta, -i.Units); err != nil {
				return reservationResult{}, err
			}
			_, err = tx.Exec(ctx, `UPDATE dsh.reservation SET remaining_units=remaining_units-$4 WHERE store_id=$1 AND operation_id=$2 AND line_id=$3`, r.storeID, i.OperationID, i.LineID, i.Units)
		}
		if err != nil {
			return reservationResult{}, err
		}
	}
	return commitOperation(ctx, tx, result)
}
