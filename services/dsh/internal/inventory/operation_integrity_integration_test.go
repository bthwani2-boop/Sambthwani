//go:build integration

package inventory

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Verify the native transaction boundary even if the trusted runtime SQL
// caller omits, mismatches, or repeats effects. No production identities.
func exerciseOperationIntegrity(t *testing.T, ctx context.Context, admin, run *pgx.Conn) {
	t.Helper()
	s, actor := fixtureID(700), fixtureID(701)
	source, dest := fixtureID(703), fixtureID(704)
	const opSQL = "INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome) VALUES($1,$2,$3,$4,$5::jsonb,'committed')"
	const effectSQL = "INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,operation_kind,on_hand_delta,reserved_delta) VALUES($1,$2,$3,$4,$5,$6)"
	deny := func(err error, state string) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != state {
			t.Fatalf("expected SQLSTATE %s, got %v", state, err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	balances := func() [4]int64 {
		t.Helper()
		var v [4]int64
		must(admin.QueryRow(ctx, "SELECT on_hand,reserved FROM dsh.stock WHERE store_id=$1 AND id=$2", s, source).Scan(&v[0], &v[1]))
		must(admin.QueryRow(ctx, "SELECT on_hand,reserved FROM dsh.stock WHERE store_id=$1 AND id=$2", s, dest).Scan(&v[2], &v[3]))
		return v
	}
	before := balances()
	receiptIntent := []byte(`{"Intent":{"StockID":"` + source + `","Units":5,"ExpectedRevision":0,"Evidence":"synthetic receipt"},"Unit":"mg","PolicyVersion":1}`)
	// The commit itself must fail if a recorded decision omits all effects.
	tx, e := run.Begin(ctx)
	must(e)
	defer rollback(tx)
	_, e = tx.Exec(ctx, opSQL, s, fixtureID(790), actor, "receive", receiptIntent)
	must(e)
	deny(tx.Commit(ctx), "23514")
	// A completed operation cannot be used for an additional receipt.
	// The existing first receipt's source is distinct from this target.
	_, e = run.Exec(ctx, effectSQL, s, fixtureID(719), dest, "receive", 5, 0)
	deny(e, "23514")
	// A stale absolute count cannot be materialized under a forged revision.
	tx, e = run.Begin(ctx)
	must(e)
	defer rollback(tx)
	correction := []byte(`{"Intent":{"StockID":"` + source + `","Units":555,"ExpectedRevision":1,"Evidence":"synthetic correction"},"Unit":"mg","PolicyVersion":1}`)
	_, e = tx.Exec(ctx, opSQL, s, fixtureID(791), actor, "correct", correction)
	must(e)
	_, e = tx.Exec(ctx, effectSQL, s, fixtureID(791), source, "correct", 5, 0)
	deny(e, "23514")
	rollback(tx)
	// The existing dispatch has been fully reconciled by actual receipts
	// and returns. A further linked return must roll back the entire effect.
	tx, e = run.Begin(ctx)
	must(e)
	defer rollback(tx)
	arrival := []byte(`{"DispatchID":"` + fixtureID(725) + `","Units":5,"Evidence":"synthetic extra return"}`)
	_, e = tx.Exec(ctx, opSQL, s, fixtureID(792), actor, "transfer_return", arrival)
	must(e)
	_, e = tx.Exec(ctx, effectSQL, s, fixtureID(792), source, "transfer_return", 5, 0)
	must(e)
	_, e = tx.Exec(ctx, "INSERT INTO dsh.stock_transfer_arrival(store_id,operation_id,dispatch_id,source_stock_id,destination_stock_id,kind) VALUES($1,$2,$3,$4,$5,'transfer_return')", s, fixtureID(792), fixtureID(725), source, dest)
	deny(e, "23514")
	rollback(tx)
	// Original history must resist ordinary DML even by the migration owner.
	for _, q := range []string{
		"UPDATE dsh.inventory_operation SET intent='{}' WHERE store_id=$1 AND id=$2",
		"DELETE FROM dsh.stock_effect WHERE store_id=$1 AND operation_id=$2",
		"DELETE FROM dsh.stock_transfer WHERE store_id=$1 AND dispatch_id=$2",
	} {
		_, e = admin.Exec(ctx, q, s, fixtureID(725))
		deny(e, "55000")
	}
	_, e = admin.Exec(ctx, "UPDATE dsh.stock_transfer_arrival SET dispatch_id=dispatch_id WHERE store_id=$1 AND operation_id=$2", s, fixtureID(728))
	deny(e, "55000")
	_, e = admin.Exec(ctx, "UPDATE dsh.reservation SET remaining_units=remaining_units-5 WHERE store_id=$1 AND operation_id=$2 AND line_id='held'", s, fixtureID(720))
	deny(e, "42501")
	if got := balances(); got != before {
		t.Fatalf("invalid operations changed balances: before %v after %v", before, got)
	}
	var n int
	must(admin.QueryRow(ctx, "SELECT count(*) FROM dsh.inventory_operation WHERE store_id=$1 AND id IN ($2,$3,$4)", s, fixtureID(790), fixtureID(791), fixtureID(792)).Scan(&n))
	if n != 0 {
		t.Fatalf("invalid operation persisted: %d", n)
	}
	t.Log("native operation closure, immutable history, revision binding, over-arrival rejection and atomic rollback passed")
	exerciseMeasureIntegrity(t, ctx, run)
}
