package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func commitOperation(ctx context.Context, tx pgx.Tx, result reservationResult) (reservationResult, error) {
	if err := tx.Commit(ctx); err != nil {
		return reservationResult{}, fmt.Errorf("%w: %w", errOutcomeUnknown, err)
	}
	return result, nil
}

func reject(reason string) reservationResult {
	return reservationResult{Outcome: "rejected", Reason: reason}
}

// operationRef binds a Store-local operation to its original actor.
type operationRef struct{ storeID, operationID, actorID string }

// operationOutcome is the original recorded decision, not current stock state.
type operationOutcome struct {
	Kind   string
	Result reservationResult
}

var errOutcomeUnavailable = errors.New("stock operation outcome unavailable")

// readOutcome reconciles by original identity without re-running an effect.
// Caller must verify current Identity disclosure privilege. Current local
// Store ownership and original actor are both required. Absence is unresolved.
func readOutcome(ctx context.Context, conn *pgx.Conn, r operationRef) (operationOutcome, error) {
	if !store.ValidID(r.operationID) {
		return operationOutcome{}, ErrDemand
	}
	tx, err := store.BeginOwner(ctx, conn, r.storeID, r.actorID)
	if err != nil {
		return operationOutcome{}, err
	}
	defer rollback(tx)
	var o operationOutcome
	err = tx.QueryRow(ctx, `SELECT kind,outcome,coalesce(reason,'') FROM dsh.inventory_operation
 WHERE store_id=$1 AND id=$2 AND actor_person_id=$3`, r.storeID, r.operationID, r.actorID).Scan(&o.Kind, &o.Result.Outcome, &o.Result.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return operationOutcome{}, errOutcomeUnavailable
	}
	if err != nil {
		return operationOutcome{}, err
	}
	return o, nil
}

// recordedOperation retains the original normalized intent. No live business
// decision is required for a replay.
type recordedOperation struct {
	intent []byte
	result reservationResult
}

// beginOperation locks current authority, then the Store-local operation
// identity, before any resource-dependent validation. Advisory hash collisions
// only serialize unrelated identities; the actual identity remains the unique
// database key. All inventory writers use this order. Readback does not wait
// for the identity lock: uncommitted outcomes remain unavailable.
func beginOperation(ctx context.Context, conn *pgx.Conn, r operationRef, kind string, exclusive bool) (pgx.Tx, *recordedOperation, error) {
	if !store.ValidID(r.operationID) {
		return nil, nil, ErrDemand
	}
	begin := store.BeginOwner
	if exclusive {
		begin = store.BeginExclusiveOwner
	}
	tx, err := begin(ctx, conn, r.storeID, r.actorID)
	if err != nil {
		return nil, nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('dsh.inventory:' || $1::text || ':' || $2::text,0))", r.storeID, r.operationID); err != nil {
		rollback(tx)
		return nil, nil, err
	}
	var prior recordedOperation
	var same bool
	err = tx.QueryRow(ctx, `SELECT actor_person_id=$3 AND kind=$4,
		CASE WHEN kind IN ('receive','correct','release','consume','move') THEN intent->'Intent' ELSE intent END,
		outcome,coalesce(reason,'') FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2`,
		r.storeID, r.operationID, r.actorID, kind).Scan(&same, &prior.intent, &prior.result.Outcome, &prior.result.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx, nil, nil
	}
	if err == nil && !same {
		err = errIntentConflict
	}
	if err != nil {
		rollback(tx)
		return nil, nil, err
	}
	return tx, &prior, nil
}

// replay compares the original caller intent, not derived current state.
// Native JSONB equality preserves the existing persisted intent semantics.
func replay(ctx context.Context, tx pgx.Tx, prior *recordedOperation, payload []byte) (reservationResult, error) {
	var same bool
	if err := tx.QueryRow(ctx, "SELECT $1::jsonb = $2::jsonb", string(prior.intent), string(payload)).Scan(&same); err != nil {
		return reservationResult{}, err
	}
	if !same {
		return reservationResult{}, errIntentConflict
	}
	return prior.result, nil
}

// recordOutcome is called only for a new identity under beginOperation.
// Unexpected duplicate writes fail atomically through the native unique key.
func recordOutcome(ctx context.Context, tx pgx.Tx, r operationRef, kind string, payload []byte, result reservationResult, hold, line any) error {
	var reason any
	if result.Reason != "" {
		reason = result.Reason
	}
	_, err := tx.Exec(ctx, `INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome,reason,reservation_operation_id,reservation_line_id)
		VALUES($1,$2,$3,$4,$5::jsonb,$6,$7,$8,$9)`, r.storeID, r.operationID, r.actorID, kind, string(payload), result.Outcome, reason, hold, line)
	return err
}

// lockStock is the shared authoritative physical-record read. Callers lock
// all affected stock IDs in ascending order. Hold writers lock their one
// original reservation first; reserve never locks existing reservations.
func lockStock(ctx context.Context, tx pgx.Tx, store, id string) (stockSnapshot, error) {
	var s stockSnapshot
	err := tx.QueryRow(ctx, `SELECT s.item_id::text,s.on_hand,s.reserved,s.revision,i.canonical_unit,i.increment,i.quantity_limit,i.policy_version
		FROM dsh.stock s JOIN dsh.inventory_item i ON (i.store_id,i.id)=(s.store_id,s.item_id)
		WHERE s.store_id=$1 AND s.id=$2 FOR UPDATE OF s FOR SHARE OF i`, store, id).Scan(&s.itemID, &s.onHand, &s.reserved, &s.revision, &s.unit, &s.increment, &s.limit, &s.policyVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, errStockReference
	}
	return s, err
}

// applyEffect is the only stock counter writer. All callers have locked the
// record and validated the domain transition. Native constraints still apply.
func applyEffect(ctx context.Context, tx pgx.Tx, store, op, kind, id string, s stockSnapshot, onHandDelta, reservedDelta int64) error {
	tag, err := tx.Exec(ctx, `UPDATE dsh.stock SET on_hand=on_hand+$3,reserved=reserved+$4,revision=revision+1
		WHERE store_id=$1 AND id=$2 AND revision=$5`, store, id, onHandDelta, reservedDelta, s.revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("locked stock invariant changed")
	}
	_, err = tx.Exec(ctx, `INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,operation_kind,on_hand_delta,reserved_delta)
		VALUES($1,$2,$3,$4,$5,$6)`, store, op, id, kind, onHandDelta, reservedDelta)
	return err
}
