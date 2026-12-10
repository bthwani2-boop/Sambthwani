package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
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
	onHand, reserved int64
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
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return reservationResult{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	// The current owner row is locked until the operation finishes. This is
	// local resource authority, not a substitute for Identity verification.
	var owner string
	err = tx.QueryRow(ctx, `SELECT owner_person_id::text FROM dsh.store WHERE id=$1 FOR SHARE`, req.storeID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && owner != req.actorID) {
		return reservationResult{}, errAuthority
	}
	if err != nil {
		return reservationResult{}, err
	}

	policies := make(map[string]MeasurePolicy, len(ids))
	snapshots := make(map[string]stockSnapshot, len(ids))
	intent := reservationIntent{Policies: make([]policyReference, 0, len(ids))}
	// Acquire physical stock locks in canonical ID order, then read item
	// measures. No policy mutation path is admitted in this increment.
	for _, id := range ids {
		var itemID string
		var p MeasurePolicy
		var s stockSnapshot
		var version int64
		err = tx.QueryRow(ctx, `SELECT s.item_id::text,s.on_hand,s.reserved,i.canonical_unit,i.increment,i.quantity_limit,i.policy_version
			FROM dsh.stock s JOIN dsh.inventory_item i ON (i.store_id,i.id)=(s.store_id,s.item_id)
			WHERE s.store_id=$1 AND s.id=$2 FOR UPDATE OF s FOR SHARE OF i`, req.storeID, id).Scan(&itemID, &s.onHand, &s.reserved, &p.CanonicalUnit, &p.Increment, &p.Limit, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return reservationResult{}, errStockReference
		}
		if err != nil {
			return reservationResult{}, err
		}
		p.Units = map[string]Scale{p.CanonicalUnit: {Numerator: 1, Denominator: 1}}
		rows, e := tx.Query(ctx, `SELECT unit,numerator,denominator FROM dsh.inventory_unit WHERE store_id=$1 AND item_id=$2`, req.storeID, itemID)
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
		intent.Policies = append(intent.Policies, policyReference{StockID: id, Version: version})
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
	var reason any
	if result.Reason != "" {
		reason = result.Reason
	}
	tag, err := tx.Exec(ctx, `INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome,reason)
		VALUES($1,$2,$3,'reserve',$4::jsonb,$5,$6) ON CONFLICT (store_id,id) DO NOTHING`, req.storeID, req.operationID, req.actorID, string(payload), result.Outcome, reason)
	if err != nil {
		return reservationResult{}, err
	}
	if tag.RowsAffected() == 0 {
		// Under READ COMMITTED the unique constraint waits for a competing
		// insertion. Read its definitive result in a fresh statement.
		var same bool
		err = tx.QueryRow(ctx, `SELECT actor_person_id=$3 AND kind='reserve' AND intent=$4::jsonb,outcome,coalesce(reason,'')
			FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2`, req.storeID, req.operationID, req.actorID, string(payload)).Scan(&same, &result.Outcome, &result.Reason)
		if err != nil {
			return reservationResult{}, err
		}
		if !same {
			return reservationResult{}, errIntentConflict
		}
		return result, nil
	}
	if result.Outcome == "committed" {
		for _, total := range intent.Demand.Totals {
			tag, err = tx.Exec(ctx, `UPDATE dsh.stock SET reserved=reserved+$3 WHERE store_id=$1 AND id=$2 AND on_hand-reserved >= $3`, req.storeID, total.StockID, total.Quanta)
			if err != nil {
				return reservationResult{}, err
			}
			if tag.RowsAffected() != 1 {
				return reservationResult{}, errors.New("locked stock invariant changed")
			}
			_, err = tx.Exec(ctx, `INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,on_hand_delta,reserved_delta) VALUES($1,$2,$3,0,$4)`, req.storeID, req.operationID, total.StockID, total.Quanta)
			if err != nil {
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
	if err = tx.Commit(ctx); err != nil {
		// A commit error is never a definitive business rejection; reconcile
		// the original identity before another effect. No automatic retry.
		return reservationResult{}, fmt.Errorf("%w: %w", errOutcomeUnknown, err)
	}
	return result, nil
}
