package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	errAuthority      = errors.New("stock operation not authorized")
	errIntentConflict = errors.New("stock operation identity conflicts")
	errStockReference = errors.New("stock reference unavailable")
	errOutcomeUnknown = errors.New("stock operation commit outcome unknown")
)

var canonicalUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// reservationRequest is internal only. actorID must come from a verified
// Identity context in the future DSH owner entry point, never client data.
// This increment admits the local Store-owner scope only; customer checkout,
// delegated grants and other authority paths are not exposed.
type reservationRequest struct {
	storeID, operationID, actorID string
	lines                         []DemandLine
}

type reservationResult struct {
	Outcome string
	Reason  string
}

type stockSnapshot struct {
	onHand, reserved, revision, increment, limit, policyVersion int64
	itemID, unit                                                string
}

type policyReference struct {
	StockID string
	Version int64
}

type reservationIntent struct {
	Demand   NormalizedDemand
	Policies []policyReference
}

func (r reservationRequest) validate() ([]string, error) {
	if !canonicalUUID.MatchString(r.storeID) || !canonicalUUID.MatchString(r.operationID) || !canonicalUUID.MatchString(r.actorID) || len(r.lines) == 0 {
		return nil, ErrDemand
	}
	stocks := make(map[string]struct{})
	for _, l := range r.lines {
		if !canonicalUUID.MatchString(l.StockID) || !validID(l.LineID) || len(l.LineID) > 128 || !utf8.ValidString(l.LineID) || strings.ContainsRune(l.LineID, 0) {
			return nil, ErrDemand
		}
		stocks[l.StockID] = struct{}{}
	}
	ids := make([]string, 0, len(stocks))
	for id := range stocks {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

// reserve is the first owner-local persistence operation. No external API or
// general authorization is exposed. All admitted writes are in one transaction.
// Its connection must belong to the DSH runtime, not migration authority.
func reserve(ctx context.Context, conn *pgx.Conn, req reservationRequest) (reservationResult, error) {
	ids, err := req.validate()
	if err != nil {
		return reservationResult{}, err
	}
	tx, err := beginOwner(ctx, conn, req.storeID, req.actorID)
	if err != nil {
		return reservationResult{}, err
	}
	defer rollback(tx)

	policies := make(map[string]MeasurePolicy, len(ids))
	snapshots := make(map[string]stockSnapshot, len(ids))
	intent := reservationIntent{Policies: make([]policyReference, 0, len(ids))}
	// Acquire physical stock locks in canonical ID order, then read item
	// measures. No policy mutation path is admitted in this increment.
	for _, id := range ids {
		s, e := lockStock(ctx, tx, req.storeID, id)
		if e != nil {
			return reservationResult{}, e
		}
		p := MeasurePolicy{CanonicalUnit: s.unit, Increment: s.increment, Limit: s.limit}
		p.Units = map[string]Scale{p.CanonicalUnit: {Numerator: 1, Denominator: 1}}
		rows, e := tx.Query(ctx, `SELECT unit,numerator,denominator FROM dsh.inventory_unit WHERE store_id=$1 AND item_id=$2`, req.storeID, s.itemID)
		if e != nil {
			return reservationResult{}, e
		}
		for rows.Next() {
			var unit string
			var scale Scale
			if e = rows.Scan(&unit, &scale.Numerator, &scale.Denominator); e != nil {
				rows.Close()
				return reservationResult{}, e
			}
			p.Units[unit] = scale
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return reservationResult{}, e
		}
		policies[id] = p
		snapshots[id] = s
		intent.Policies = append(intent.Policies, policyReference{StockID: id, Version: s.policyVersion})
	}
	intent.Demand, err = NormalizeDemand(req.lines, policies)
	if err != nil {
		return reservationResult{}, err
	}
	payload, err := json.Marshal(intent)
	if err != nil {
		return reservationResult{}, err
	}

	// Validate aggregate availability under the same locks. Business rejection
	// is a durable result and must have no reservation or stock effect.
	result := reservationResult{Outcome: "committed"}
	for _, total := range intent.Demand.Totals {
		s := snapshots[total.StockID]
		if total.Quanta > s.onHand-s.reserved {
			result = reservationResult{Outcome: "rejected", Reason: "insufficient_stock"}
			break
		}
	}
	result, fresh, err := recordOutcome(ctx, tx, req.storeID, req.operationID, req.actorID, "reserve", payload, result, nil, nil)
	if err != nil || !fresh {
		return result, err
	}
	if result.Outcome == "committed" {
		for _, total := range intent.Demand.Totals {
			if err = applyEffect(ctx, tx, req.storeID, req.operationID, "reserve", total.StockID, snapshots[total.StockID], 0, total.Quanta); err != nil {
				return reservationResult{}, err
			}
		}
		for _, line := range intent.Demand.Lines {
			_, err = tx.Exec(ctx, `INSERT INTO dsh.reservation(store_id,operation_id,line_id,stock_id,original_units,remaining_units) VALUES($1,$2,$3,$4,$5,$5)`, req.storeID, req.operationID, line.LineID, line.StockID, line.Quanta)
			if err != nil {
				return reservationResult{}, err
			}
		}
	}
	return commitOperation(ctx, tx, result)
}
