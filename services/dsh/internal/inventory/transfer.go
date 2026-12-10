package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

// Verified physical evidence and current Identity privilege remain
// preconditions of these internal commands, not a public capability.
type transferDispatch struct {
	Source, Destination     string
	Units, ExpectedRevision int64
	Evidence                string
}
type transferArrival struct {
	DispatchID string
	Units      int64
	Evidence   string
}

// dispatchTransfer moves unreserved physical quantity into transit. Neither
// a reservation relocation nor an anticipated receipt creates destination stock.
func dispatchTransfer(ctx context.Context, conn *pgx.Conn, r operationRef, i transferDispatch) (reservationResult, error) {
	if !store.ValidID(r.operationID) || !store.ValidID(i.Source) || !store.ValidID(i.Destination) ||
		i.Units <= 0 || i.ExpectedRevision <= 0 || !boundedReference(i.Evidence) {
		return reservationResult{}, ErrDemand
	}
	const kind = "transfer_dispatch"
	tx, prior, err := beginOperation(ctx, conn, r, kind, true)
	if err != nil {
		return reservationResult{}, err
	}
	defer rollback(tx)
	payload, err := json.Marshal(i)
	if err != nil {
		return reservationResult{}, err
	}
	if prior != nil {
		return replay(ctx, tx, prior, payload)
	}
	ids := []string{i.Source, i.Destination}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	stocks := make(map[string]stockSnapshot, len(ids))
	for _, id := range ids {
		s, e := lockStock(ctx, tx, r.storeID, id)
		if e != nil {
			return reservationResult{}, e
		}
		stocks[id] = s
	}
	s, d := stocks[i.Source], stocks[i.Destination]
	if i.Units > s.limit || i.Units%s.increment != 0 {
		return reservationResult{}, ErrPrecision
	}
	result := reservationResult{Outcome: "committed"}
	switch {
	case i.Source == i.Destination || s.itemID != d.itemID || s.unit != d.unit || s.policyVersion != d.policyVersion:
		result = reject("destination_ineligible")
	case i.ExpectedRevision != s.revision:
		result = reject("stale_stock")
	case i.Units > s.onHand-s.reserved:
		result = reject("insufficient_stock")
	}
	if err = recordOutcome(ctx, tx, r, kind, payload, result, nil, nil); err != nil {
		return reservationResult{}, err
	}
	if result.Outcome == "committed" {
		if err = applyEffect(ctx, tx, r.storeID, r.operationID, kind, i.Source, s, -i.Units, 0); err != nil {
			return reservationResult{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO dsh.stock_transfer(store_id,dispatch_id,source_stock_id,destination_stock_id,item_id)
			VALUES($1,$2,$3,$4,$5)`, r.storeID, r.operationID, i.Source, i.Destination, s.itemID)
		if err != nil {
			return reservationResult{}, err
		}
	}
	return commitOperation(ctx, tx, result)
}

// arriveTransfer records verified physical arrival at the destination or
// verified return to the original source. Outstanding transit is derived
// from the dispatch and arrival effects in the same locked Store, never
// a second balance. A lost/cancelled delivery is not proof of return.
func arriveTransfer(ctx context.Context, conn *pgx.Conn, r operationRef, kind string, i transferArrival) (reservationResult, error) {
	if !store.ValidID(r.operationID) || !store.ValidID(i.DispatchID) || i.Units <= 0 || !boundedReference(i.Evidence) ||
		(kind != "transfer_receive" && kind != "transfer_return") {
		return reservationResult{}, ErrDemand
	}
	tx, prior, err := beginOperation(ctx, conn, r, kind, true)
	if err != nil {
		return reservationResult{}, err
	}
	defer rollback(tx)
	payload, err := json.Marshal(i)
	if err != nil {
		return reservationResult{}, err
	}
	if prior != nil {
		return replay(ctx, tx, prior, payload)
	}
	var source, dest string
	var remaining int64
	err = tx.QueryRow(ctx, `SELECT t.source_stock_id::text,t.destination_stock_id::text,
		(-e.on_hand_delta - coalesce((SELECT sum(ae.on_hand_delta) FROM dsh.stock_transfer_arrival a
		JOIN dsh.stock_effect ae ON (ae.store_id,ae.operation_id,ae.stock_id)=(a.store_id,a.operation_id,a.stock_id)
		WHERE (a.store_id,a.dispatch_id)=(t.store_id,t.dispatch_id)),0))::bigint
		FROM dsh.stock_transfer t JOIN dsh.stock_effect e ON (e.store_id,e.operation_id,e.stock_id)=(t.store_id,t.dispatch_id,t.source_stock_id)
		WHERE (t.store_id,t.dispatch_id)=($1,$2)`, r.storeID, i.DispatchID).Scan(&source, &dest, &remaining)
	result := reservationResult{Outcome: "committed"}
	var s stockSnapshot
	target := dest
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		result = reject("reference_unavailable")
	case err != nil:
		return reservationResult{}, err
	case remaining < 0:
		return reservationResult{}, errors.New("transfer transit invariant violated")
	default:
		if kind == "transfer_return" {
			target = source
		}
		s, err = lockStock(ctx, tx, r.storeID, target)
		if err != nil {
			return reservationResult{}, err
		}
		if i.Units > s.limit || i.Units%s.increment != 0 {
			return reservationResult{}, ErrPrecision
		}
		if i.Units > remaining {
			result = reject("transit_quantity")
		} else if i.Units > s.limit-s.onHand {
			result = reject("quantity_limit")
		}
	}
	if err = recordOutcome(ctx, tx, r, kind, payload, result, nil, nil); err != nil {
		return reservationResult{}, err
	}
	if result.Outcome == "committed" {
		if err = applyEffect(ctx, tx, r.storeID, r.operationID, kind, target, s, i.Units, 0); err != nil {
			return reservationResult{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO dsh.stock_transfer_arrival(store_id,operation_id,dispatch_id,source_stock_id,destination_stock_id,kind)
			VALUES($1,$2,$3,$4,$5,$6)`, r.storeID, r.operationID, i.DispatchID, source, dest, kind)
		if err != nil {
			return reservationResult{}, err
		}
	}
	return commitOperation(ctx, tx, result)
}
