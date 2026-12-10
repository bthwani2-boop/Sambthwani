//go:build integration

package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func exerciseLifecycle(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	store, actor := fixtureID(200), fixtureID(201)
	item, wrongItem := fixtureID(202), fixtureID(203)
	a, b, c := fixtureID(210), fixtureID(211), fixtureID(212)
	exec := func(conn *pgx.Conn, sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(admin, "INSERT INTO dsh.store(id,owner_person_id,relation) VALUES($1,$2,'DIRECT')", store, actor)
	for i, id := range []string{item, wrongItem} {
		fixtureAdmission(t, ctx, run, operationRef{store, fixtureID(10000 + i), actor}, itemIntent{ItemID: id, CanonicalUnit: "mg", Increment: 1, Limit: 2000})
	}
	for i, id := range []string{a, b, c} {
		loc := fixtureID(220 + i)
		fixtureAdmission(t, ctx, run, operationRef{store, fixtureID(10010 + 2*i), actor}, locationIntent{loc})
		it := item
		if i == 2 {
			it = wrongItem
		}
		fixtureAdmission(t, ctx, run, operationRef{store, fixtureID(10011 + 2*i), actor}, openStockIntent{id, it, loc})
	}
	adjust := func(n int, kind, stock string, units, revision int64) adjustmentRequest {
		return adjustmentRequest{storeID: store, actorID: actor, operationID: fixtureID(n), kind: kind, intent: adjustmentIntent{StockID: stock, Units: units, ExpectedRevision: revision, Evidence: fixtureID(n)}}
	}
	hold := func(n int, kind, dest string, units int64) holdRequest {
		return holdRequest{storeID: store, actorID: actor, operationID: fixtureID(n), kind: kind, intent: holdIntent{OperationID: fixtureID(240), LineID: "original", Destination: dest, Units: units}}
	}
	want := func(got reservationResult, err error, outcome, reason string) {
		t.Helper()
		if err != nil || got != (reservationResult{Outcome: outcome, Reason: reason}) {
			t.Fatalf("got %#v %v; want %s/%s", got, err, outcome, reason)
		}
	}
	adj := func(conn *pgx.Conn, r adjustmentRequest, outcome, reason string) {
		t.Helper()
		got, e := adjustStock(ctx, conn, r)
		want(got, e, outcome, reason)
	}
	trans := func(conn *pgx.Conn, r holdRequest, outcome, reason string) {
		t.Helper()
		got, e := transitionHold(ctx, conn, r)
		want(got, e, outcome, reason)
	}
	check := func(id string, physical, reserved int64) {
		t.Helper()
		var p, r, pe, re, h int64
		e := admin.QueryRow(ctx, `SELECT on_hand,reserved,
		(SELECT coalesce(sum(on_hand_delta),0)::bigint FROM dsh.stock_effect e WHERE (e.store_id,e.stock_id)=(s.store_id,s.id)),
		(SELECT coalesce(sum(reserved_delta),0)::bigint FROM dsh.stock_effect e WHERE (e.store_id,e.stock_id)=(s.store_id,s.id)),
		(SELECT coalesce(sum(remaining_units),0)::bigint FROM dsh.reservation h WHERE (h.store_id,h.stock_id)=(s.store_id,s.id))
		FROM dsh.stock s WHERE store_id=$1 AND id=$2`, store, id).Scan(&p, &r, &pe, &re, &h)
		if e != nil || p != physical || pe != physical || r != reserved || re != reserved || h != reserved {
			t.Fatalf("stock %s physical=%d/%d reserved=%d/%d/%d err=%v", id, p, pe, r, re, h, e)
		}
	}
	revision := func(id string) int64 {
		t.Helper()
		var v int64
		if e := admin.QueryRow(ctx, "SELECT revision FROM dsh.stock WHERE store_id=$1 AND id=$2", store, id).Scan(&v); e != nil {
			t.Fatal(e)
		}
		return v
	}
	receive := adjust(230, "receive", a, 1000, 0)
	adj(run, receive, "committed", "")
	adj(other, receive, "committed", "")
	check(a, 1000, 0)
	adj(run, adjust(231, "receive", a, 1001, 0), "rejected", "quantity_limit")
	adj(run, adjust(232, "receive", b, 500, 0), "committed", "")
	adj(run, adjust(233, "receive", c, 1000, 0), "committed", "")
	correct := adjust(234, "correct", a, 900, revision(a))
	adj(run, correct, "committed", "")
	adj(other, correct, "committed", "")
	check(a, 900, 0)
	adj(run, adjust(235, "correct", a, 800, 1), "rejected", "stale_stock")
	adj(run, adjust(236, "correct", a, 900, revision(a)), "rejected", "no_change")
	r := reservationRequest{storeID: store, actorID: actor, operationID: fixtureID(240), lines: []DemandLine{{LineID: "original", StockID: a, Amount: "700", Unit: "mg"}}}
	got, e := reserve(ctx, run, r)
	want(got, e, "committed", "")
	check(a, 900, 700)
	// Physical count below outstanding holds is an attributed shortage,
	// never an automatic release or fabricated count.
	adj(run, adjust(241, "correct", a, 400, revision(a)), "committed", "")
	check(a, 400, 700)
	got, e = reserve(ctx, run, reservationRequest{storeID: store, actorID: actor, operationID: fixtureID(242), lines: []DemandLine{{LineID: "new", StockID: a, Amount: "1", Unit: "mg"}}})
	want(got, e, "rejected", "insufficient_stock")
	trans(run, hold(243, "consume", "", 500), "rejected", "insufficient_stock")
	trans(run, hold(244, "move", b, 700), "rejected", "insufficient_stock")
	trans(run, hold(245, "move", c, 700), "rejected", "destination_ineligible")
	trans(run, hold(246, "move", b, 100), "rejected", "hold_quantity")
	trans(run, hold(247, "release", "", 100), "committed", "")
	trans(other, hold(247, "release", "", 100), "committed", "")
	check(a, 400, 600)
	adj(run, adjust(248, "receive", b, 300, 0), "committed", "")
	trans(other, hold(244, "move", b, 700), "rejected", "insufficient_stock")
	// Move the full remaining hold, leaving the physical counts alone.
	move := hold(249, "move", b, 600)
	trans(run, move, "committed", "")
	trans(other, move, "committed", "")
	check(a, 400, 0)
	check(b, 800, 600)
	// Exact reserve replay after relocation returns the original outcome.
	got, e = reserve(ctx, other, r)
	want(got, e, "committed", "")
	trans(run, hold(250, "consume", "", 250), "committed", "")
	trans(other, hold(250, "consume", "", 250), "committed", "")
	check(b, 550, 350)
	trans(run, hold(251, "consume", "", 351), "rejected", "hold_quantity")
	trans(run, hold(252, "release", "", 350), "committed", "")
	check(b, 550, 0)
	trans(other, hold(249, "move", b, 600), "committed", "")
	trans(run, hold(253, "release", "", 1), "rejected", "hold_quantity")
	changed := hold(250, "release", "", 250)
	_, e = transitionHold(ctx, run, changed)
	if !errors.Is(e, errIntentConflict) {
		t.Fatalf("cross-kind identity: %v", e)
	}
	unauthorized := adjust(254, "receive", b, 10, 0)
	unauthorized.actorID = fixtureID(3)
	_, e = adjustStock(ctx, run, unauthorized)
	if !errors.Is(e, errAuthority) {
		t.Fatalf("unauthorized receipt: %v", e)
	}
	cross := hold(255, "move", fixtureID(20), 1)
	_, e = transitionHold(ctx, run, cross)
	if !errors.Is(e, errStockReference) {
		t.Fatalf("cross-store destination: %v", e)
	}
	// Verify wrong movement shapes cannot be linked to another operation kind.
	_, e = run.Exec(ctx, "INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,operation_kind,on_hand_delta,reserved_delta) VALUES($1,$2,$3,'reserve',0,1)", store, fixtureID(230), c)
	var pgErr *pgconn.PgError
	if !errors.As(e, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("wrong-kind effect: %v", e)
	}
	var bad int
	if e = admin.QueryRow(ctx, `SELECT count(*) FROM dsh.stock_effect e JOIN dsh.inventory_operation o
	ON (o.store_id,o.id)=(e.store_id,e.operation_id) WHERE e.store_id=$1 AND o.outcome<>'committed'`, store).Scan(&bad); e != nil || bad != 0 {
		t.Fatalf("rejected effects=%d %v", bad, e)
	}
	check(a, 400, 0)
	check(b, 550, 0)
	check(c, 1000, 0)
	t.Log("actual receipts, versioned correction, shortage, partial release/consume, relocation, durable rejection/replay and full movement conservation passed")
	// A committed receipt cannot own reservation rows, even if inserted
	// directly by the trusted runtime role.
	_, e = run.Exec(ctx, "INSERT INTO dsh.reservation(store_id,operation_id,line_id,stock_id,original_units,remaining_units) VALUES($1,$2,'wrong-kind',$3,1,1)", store, fixtureID(230), c)
	if !errors.As(e, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("direct reservation writer denial: %v", e)
	}

	type response struct {
		result reservationResult
		err    error
	}
	type writer func(*pgx.Conn) (reservationResult, error)
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "lifecycle-observer")
	compete := func(stock string, f, g writer) [2]response {
		t.Helper()
		lock, err := admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Rollback(context.Background())
		if _, err = lock.Exec(ctx, "SELECT id FROM dsh.stock WHERE store_id=$1 AND id=$2 FOR UPDATE", store, stock); err != nil {
			t.Fatal(err)
		}
		done := make(chan response, 2)
		go func() { v, e := f(run); done <- response{v, e} }()
		go func() { v, e := g(other); done <- response{v, e} }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var waiting int
			if err = observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE application_name IN ('inventory-writer','inventory-writer-other') AND wait_event_type='Lock'").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting == 2 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("two competing lifecycle lock waits not observed")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err = lock.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		var results [2]response
		for i := range results {
			select {
			case results[i] = <-done:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		return results
	}
	verifyRace := func(results [2]response, reason string) {
		t.Helper()
		wins, losses := 0, 0
		for _, r := range results {
			if r.err != nil {
				t.Fatal(r.err)
			}
			if r.result.Outcome == "committed" {
				wins++
			} else if r.result == (reservationResult{Outcome: "rejected", Reason: reason}) {
				losses++
			} else {
				t.Fatal(r.result)
			}
		}
		if wins != 1 || losses != 1 {
			t.Fatalf("race %d/%d", wins, losses)
		}
	}
	// Competing correction requests based on the same revision: one stale.
	rev := revision(c)
	verifyRace(compete(c, func(conn *pgx.Conn) (reservationResult, error) {
		return adjustStock(ctx, conn, adjust(260, "correct", c, 900, rev))
	}, func(conn *pgx.Conn) (reservationResult, error) {
		return adjustStock(ctx, conn, adjust(261, "correct", c, 800, rev))
	}), "stale_stock")
	var actual int64
	if e = admin.QueryRow(ctx, "SELECT on_hand FROM dsh.stock WHERE store_id=$1 AND id=$2", store, c).Scan(&actual); e != nil || (actual != 800 && actual != 900) {
		t.Fatalf("correction race count %d %v", actual, e)
	}
	check(c, actual, 0)
	// New hold: a move failing on the destination effect must roll back
	// the source, the operation record, and the hold reference together.
	next := reservationRequest{storeID: store, actorID: actor, operationID: fixtureID(262), lines: []DemandLine{{LineID: "next", StockID: a, Amount: "300", Unit: "mg"}}}
	got, e = reserve(ctx, run, next)
	want(got, e, "committed", "")
	nextHold := func(n int, kind, dest string, units int64) holdRequest {
		return holdRequest{storeID: store, actorID: actor, operationID: fixtureID(n), kind: kind, intent: holdIntent{OperationID: fixtureID(262), LineID: "next", Destination: dest, Units: units}}
	}
	exec(admin, "ALTER TABLE dsh.stock_effect ADD CONSTRAINT lifecycle_failure_only CHECK (operation_id <> '"+fixtureID(263)+"'::uuid OR operation_kind <> 'move' OR reserved_delta < 0)")
	_, e = transitionHold(ctx, run, nextHold(263, "move", b, 300))
	if !errors.As(e, &pgErr) || pgErr.ConstraintName != "lifecycle_failure_only" {
		t.Fatalf("expected move failure %v", e)
	}
	exec(admin, "ALTER TABLE dsh.stock_effect DROP CONSTRAINT lifecycle_failure_only")
	check(a, 400, 300)
	check(b, 550, 0)
	var remaining int64
	var location string
	if e = admin.QueryRow(ctx, "SELECT remaining_units,stock_id::text FROM dsh.reservation WHERE store_id=$1 AND operation_id=$2 AND line_id='next'", store, fixtureID(262)).Scan(&remaining, &location); e != nil || remaining != 300 || location != a {
		t.Fatalf("rollback hold %d %s %v", remaining, location, e)
	}
	if e = admin.QueryRow(ctx, "SELECT count(*) FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2", store, fixtureID(263)).Scan(&bad); e != nil || bad != 0 {
		t.Fatalf("rollback operation %d %v", bad, e)
	}
	// Relocation and a new reservation compete for the same destination.
	newReserve := reservationRequest{storeID: store, actorID: actor, operationID: fixtureID(264), lines: []DemandLine{{LineID: "competing", StockID: b, Amount: "400", Unit: "mg"}}}
	verifyRace(compete(b, func(conn *pgx.Conn) (reservationResult, error) {
		return transitionHold(ctx, conn, nextHold(263, "move", b, 300))
	}, func(conn *pgx.Conn) (reservationResult, error) { return reserve(ctx, conn, newReserve) }), "insufficient_stock")
	if e = admin.QueryRow(ctx, "SELECT stock_id::text FROM dsh.reservation WHERE store_id=$1 AND operation_id=$2 AND line_id='next'", store, fixtureID(262)).Scan(&location); e != nil {
		t.Fatal(e)
	}
	if location == a {
		check(a, 400, 300)
		check(b, 550, 400)
	} else if location == b {
		check(a, 400, 0)
		check(b, 550, 300)
	} else {
		t.Fatal(location)
	}
	// Consume and release the same 300-unit hold concurrently. Each asks
	// for 200; at most one may succeed, and the remaining hold is 100.
	verifyRace(compete(location, func(conn *pgx.Conn) (reservationResult, error) {
		return transitionHold(ctx, conn, nextHold(265, "consume", "", 200))
	}, func(conn *pgx.Conn) (reservationResult, error) {
		return transitionHold(ctx, conn, nextHold(266, "release", "", 200))
	}), "hold_quantity")
	if e = admin.QueryRow(ctx, "SELECT remaining_units FROM dsh.reservation WHERE store_id=$1 AND operation_id=$2 AND line_id='next'", store, fixtureID(262)).Scan(&remaining); e != nil || remaining != 100 {
		t.Fatalf("competing hold %d %v", remaining, e)
	}
	var consumed bool
	if e = admin.QueryRow(ctx, "SELECT outcome='committed' FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2", store, fixtureID(265)).Scan(&consumed); e != nil {
		t.Fatal(e)
	}
	delta := int64(0)
	if consumed {
		delta = 200
	}
	if location == a {
		check(a, 400-delta, 100)
		check(b, 550, 400)
	} else {
		check(a, 400, 0)
		check(b, 550-delta, 100)
	}
	check(c, actual, 0)
	t.Log("competing correction, relocation versus reservation, consume versus release, and atomic relocation rollback passed")
}
