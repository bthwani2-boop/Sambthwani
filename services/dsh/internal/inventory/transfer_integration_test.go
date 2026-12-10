//go:build integration

package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func exerciseTransfer(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	s, a, item := fixtureID(700), fixtureID(701), fixtureID(702)
	src, dst, wrong := fixtureID(703), fixtureID(704), fixtureID(705)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	req := func(n int) operationRef {
		return operationRef{storeID: s, actorID: a, operationID: fixtureID(n)}
	}
	want := func(got reservationResult, e error, outcome, reason string) {
		t.Helper()
		if e != nil || got != (reservationResult{Outcome: outcome, Reason: reason}) {
			t.Fatalf("got %#v %v want %s/%s", got, e, outcome, reason)
		}
	}
	committed := func(got reservationResult, e error) { t.Helper(); want(got, e, "committed", "") }
	_, e := store.CreateDraft(ctx, run, a, store.DraftIntent{StoreID: s, OperationID: fixtureID(706), Name: "Transfer test", Relation: "DIRECT"})
	must(e)
	committed(createItem(ctx, run, req(707), itemIntent{ItemID: item, CanonicalUnit: "mg", Increment: 5, Limit: 1000}))
	committed(createItem(ctx, run, req(708), itemIntent{ItemID: fixtureID(709), CanonicalUnit: "mg", Increment: 5, Limit: 1000}))
	for j, id := range []string{src, dst, wrong} {
		loc := fixtureID(710 + j)
		it := item
		if id == wrong {
			it = fixtureID(709)
		}
		committed(createLocation(ctx, run, req(713+j), locationIntent{loc}))
		committed(openStock(ctx, run, req(716+j), openStockIntent{StockID: id, ItemID: it, LocationID: loc}))
	}
	adj := func(n int, id string, units int64) {
		t.Helper()
		committed(adjustStock(ctx, run, adjustmentRequest{storeID: s, actorID: a, operationID: fixtureID(n), kind: "receive", intent: adjustmentIntent{StockID: id, Units: units, Evidence: "synthetic receipt"}}))
	}
	adj(719, src, 1000)
	committed(reserve(ctx, run, reservationRequest{storeID: s, actorID: a, operationID: fixtureID(720), lines: []DemandLine{{LineID: "held", StockID: src, Amount: "200", Unit: "mg"}}}))
	dispatch := transferDispatch{Source: src, Destination: dst, Units: 600, ExpectedRevision: 3, Evidence: "synthetic dispatch"}
	bad := dispatch
	bad.Units = 805
	r, e := dispatchTransfer(ctx, run, req(721), bad)
	want(r, e, "rejected", "insufficient_stock")
	bad = dispatch
	bad.Destination = wrong
	r, e = dispatchTransfer(ctx, run, req(722), bad)
	want(r, e, "rejected", "destination_ineligible")
	bad = dispatch
	bad.ExpectedRevision = 2
	r, e = dispatchTransfer(ctx, run, req(723), bad)
	want(r, e, "rejected", "stale_stock")
	bad = dispatch
	bad.Units = 601
	_, e = dispatchTransfer(ctx, run, req(724), bad)
	if !errors.Is(e, ErrPrecision) {
		t.Fatal(e)
	}
	arrival := transferArrival{DispatchID: fixtureID(725), Units: 250, Evidence: "synthetic arrival"}
	r, e = arriveTransfer(ctx, run, req(726), "transfer_receive", arrival)
	want(r, e, "rejected", "reference_unavailable")
	// A syntactically valid arrival can be definitively rejected before its
	// dispatch exists. A later measure lookup must not change that result.
	invalidArrival := arrival
	invalidArrival.Units = 251
	r, e = arriveTransfer(ctx, run, req(739), "transfer_receive", invalidArrival)
	want(r, e, "rejected", "reference_unavailable")
	committed(dispatchTransfer(ctx, run, req(725), dispatch))
	r, e = arriveTransfer(ctx, other, req(739), "transfer_receive", invalidArrival)
	want(r, e, "rejected", "reference_unavailable")
	// The same quantity under a fresh identity must still fail validation.
	_, e = arriveTransfer(ctx, other, req(740), "transfer_receive", invalidArrival)
	if !errors.Is(e, ErrPrecision) {
		t.Fatalf("fresh arrival precision: %v", e)
	}
	invalidArrival.DispatchID = fixtureID(741)
	_, e = arriveTransfer(ctx, other, req(739), "transfer_receive", invalidArrival)
	if !errors.Is(e, errIntentConflict) {
		t.Fatalf("changed unavailable dispatch: %v", e)
	}
	// A dispatch identity cannot be reused for a different kind, even when
	// its new referenced resource is absent.
	_, e = arriveTransfer(ctx, other, req(725), "transfer_return", invalidArrival)
	if !errors.Is(e, errIntentConflict) {
		t.Fatalf("dispatch/arrival identity conflict: %v", e)
	}
	committed(dispatchTransfer(ctx, other, req(725), dispatch))
	bad = dispatch
	bad.Units = 500
	bad.Destination = fixtureID(741)
	_, e = dispatchTransfer(ctx, run, req(725), bad)
	if !errors.Is(e, errIntentConflict) {
		t.Fatal(e)
	}
	check := func(source, dest, transit int64) {
		t.Helper()
		var x, y, z, held int64
		must(admin.QueryRow(ctx, "SELECT on_hand,reserved FROM dsh.stock WHERE store_id=$1 AND id=$2", s, src).Scan(&x, &held))
		must(admin.QueryRow(ctx, "SELECT on_hand FROM dsh.stock WHERE store_id=$1 AND id=$2", s, dst).Scan(&y))
		must(admin.QueryRow(ctx, `SELECT (-e.on_hand_delta-coalesce((SELECT sum(ae.on_hand_delta) FROM dsh.stock_transfer_arrival a JOIN dsh.stock_effect ae ON (ae.store_id,ae.operation_id,ae.stock_id)=(a.store_id,a.operation_id,a.stock_id) WHERE a.store_id=t.store_id AND a.dispatch_id=t.dispatch_id),0))::bigint FROM dsh.stock_transfer t JOIN dsh.stock_effect e ON (e.store_id,e.operation_id,e.stock_id)=(t.store_id,t.dispatch_id,t.source_stock_id) WHERE t.store_id=$1 AND t.dispatch_id=$2`, s, arrival.DispatchID).Scan(&z))
		if x != source || y != dest || z != transit || held != 200 {
			t.Fatalf("source/dest/transit/held %d/%d/%d/%d", x, y, z, held)
		}
	}
	check(400, 0, 600)
	r, e = reserve(ctx, other, reservationRequest{storeID: s, actorID: a, operationID: fixtureID(727), lines: []DemandLine{{LineID: "not arrived", StockID: dst, Amount: "5", Unit: "mg"}}})
	want(r, e, "rejected", "insufficient_stock")
	r, e = arriveTransfer(ctx, other, req(726), "transfer_receive", arrival)
	want(r, e, "rejected", "reference_unavailable")
	// Induced failure after effect insert rolls back the entire arrival.
	var role string
	must(run.QueryRow(ctx, "SELECT current_user").Scan(&role))
	roleSQL := pgx.Identifier{role}.Sanitize()
	_, e = admin.Exec(ctx, "REVOKE INSERT ON dsh.stock_transfer_arrival FROM "+roleSQL)
	must(e)
	_, e = arriveTransfer(ctx, run, req(728), "transfer_receive", arrival)
	_, restoreErr := admin.Exec(ctx, "GRANT INSERT ON dsh.stock_transfer_arrival TO "+roleSQL)
	must(restoreErr)
	var pe *pgconn.PgError
	if !errors.As(e, &pe) || pe.Code != "42501" {
		t.Fatal(e)
	}
	check(400, 0, 600)
	var count int
	must(admin.QueryRow(ctx, "SELECT count(*) FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2", s, fixtureID(728)).Scan(&count))
	if count != 0 {
		t.Fatal("partial operation")
	}
	committed(arriveTransfer(ctx, run, req(728), "transfer_receive", arrival))
	committed(arriveTransfer(ctx, other, req(728), "transfer_receive", arrival))
	changed := arrival
	changed.Units = 200
	_, e = arriveTransfer(ctx, run, req(728), "transfer_receive", changed)
	if !errors.Is(e, errIntentConflict) {
		t.Fatal(e)
	}
	back := arrival
	back.Units = 100
	back.Evidence = "synthetic physical return"
	committed(arriveTransfer(ctx, run, req(729), "transfer_return", back))
	check(500, 250, 250)
	tooMuch := arrival
	tooMuch.Units = 255
	r, e = arriveTransfer(ctx, run, req(730), "transfer_receive", tooMuch)
	want(r, e, "rejected", "transit_quantity")
	// Real competing receipts for the same outstanding amount.
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "transfer-observer")
	var p1, p2 int32
	must(run.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&p1))
	must(other.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&p2))
	lock, e := admin.Begin(ctx)
	must(e)
	defer lock.Rollback(context.Background())
	_, e = lock.Exec(ctx, "SELECT id FROM dsh.store WHERE id=$1 FOR NO KEY UPDATE", s)
	must(e)
	type response struct {
		r reservationResult
		e error
	}
	done := make(chan response, 2)
	for j, c := range []*pgx.Conn{run, other} {
		go func(j int, c *pgx.Conn) {
			r, e := arriveTransfer(ctx, c, req(731+j), "transfer_receive", changed)
			done <- response{r, e}
		}(j, c)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		must(observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid IN ($1,$2) AND wait_event_type='Lock'", p1, p2).Scan(&waiting))
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("transfer lock waits not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(lock.Commit(ctx))
	wins, losses := 0, 0
	for range 2 {
		select {
		case x := <-done:
			must(x.e)
			switch x.r {
			case reservationResult{Outcome: "committed"}:
				wins++
			case reservationResult{Outcome: "rejected", Reason: "transit_quantity"}:
				losses++
			default:
				t.Fatal(x.r)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("receipt race %d/%d", wins, losses)
	}
	check(500, 450, 50)
	// Destination capacity refusal preserves remaining transit. A confirmed
	// return uses a new attributable effect, not automatic cancellation.
	adj(733, dst, 550)
	check(500, 1000, 50)
	last := arrival
	last.Units = 50
	r, e = arriveTransfer(ctx, run, req(734), "transfer_receive", last)
	want(r, e, "rejected", "quantity_limit")
	last.Evidence = "synthetic final return"
	committed(arriveTransfer(ctx, run, req(735), "transfer_return", last))
	check(550, 1000, 0)
	r, e = arriveTransfer(ctx, other, req(736), "transfer_return", last)
	want(r, e, "rejected", "transit_quantity")
	foreign := req(737)
	foreign.actorID = fixtureID(738)
	_, e = arriveTransfer(ctx, run, foreign, "transfer_receive", last)
	if !errors.Is(e, errAuthority) {
		t.Fatal(e)
	}
	// Conservation against actual history for all new physical stock records.
	must(admin.QueryRow(ctx, `SELECT count(*) FROM dsh.stock s WHERE store_id=$1 AND (on_hand<>(SELECT coalesce(sum(on_hand_delta),0) FROM dsh.stock_effect e WHERE (e.store_id,e.stock_id)=(s.store_id,s.id)) OR reserved<>(SELECT coalesce(sum(remaining_units),0) FROM dsh.reservation r WHERE (r.store_id,r.stock_id)=(s.store_id,s.id)))`, s).Scan(&count))
	if count != 0 {
		t.Fatal("stock conservation")
	}
	t.Log("physical dispatch, transit exclusion, partial arrival and return, capacity refusal, durable replay, atomic rollback, competing receipt and conservation passed")
}
