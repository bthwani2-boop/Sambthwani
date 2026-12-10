//go:build integration

package inventory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func fixtureID(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012x", n) }

func integrationConnection(t *testing.T, ctx context.Context, env, app string) *pgx.Conn {
	t.Helper()
	dsn := os.Getenv(env)
	if dsn == "" {
		t.Fatalf("%s must identify the isolated test database", env)
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || cfg.Database != "sambthwani_inventory_test" {
		t.Fatal("refuse non-test database")
	}
	cfg.RuntimeParams["application_name"] = app
	c, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("test connection: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	var db string
	if err = c.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil || db != cfg.Database {
		t.Fatal("database identity mismatch")
	}
	return c
}

func TestPostgresReserve(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	admin := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "inventory-fixtures")
	run := integrationConnection(t, ctx, "DSH_TEST_DSN", "inventory-writer")
	other := integrationConnection(t, ctx, "DSH_TEST_DSN", "inventory-writer-other")
	var adminRole, runRole string
	var privileged bool
	if err := admin.QueryRow(ctx, "SELECT current_user").Scan(&adminRole); err != nil {
		t.Fatal(err)
	}
	if err := run.QueryRow(ctx, "SELECT current_user, rolsuper FROM pg_roles WHERE rolname=current_user").Scan(&runRole, &privileged); err != nil {
		t.Fatal(err)
	}
	if privileged || runRole == adminRole {
		t.Fatal("test runtime must be a distinct non-superuser")
	}
	var count int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM dsh.store").Scan(&count); err != nil || count != 0 {
		t.Fatal("test requires empty migrated database")
	}
	exec := func(c *pgx.Conn, sql string, args ...any) {
		t.Helper()
		if _, err := c.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	sqlDenied := func(c *pgx.Conn, code, sql string, args ...any) {
		t.Helper()
		_, err := c.Exec(ctx, sql, args...)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != code {
			t.Fatalf("expected SQLSTATE %s, got %v", code, err)
		}
	}
	store, storeB, actor, actorB := fixtureID(1), fixtureID(2), fixtureID(3), fixtureID(4)
	item, location := fixtureID(5), fixtureID(6)
	a, b, c, foreign := fixtureID(10), fixtureID(11), fixtureID(12), fixtureID(20)
	exec(admin, "INSERT INTO dsh.store(id,owner_person_id,relation) VALUES($1,$2,'DIRECT'),($3,$4,'MARKETPLACE')", store, actor, storeB, actorB)
	for _, s := range []struct{ id, owner string }{{store, actor}, {storeB, actorB}} {
		fixtureAdmission(t, ctx, run, operationRef{s.id, fixtureID(10000), s.owner}, itemIntent{ItemID: item, CanonicalUnit: "mg", Increment: 1, Limit: 10000000, Units: map[string]Scale{"g": {1000, 1}}})
		fixtureAdmission(t, ctx, run, operationRef{s.id, fixtureID(10001), s.owner}, locationIntent{location})
	}
	for i, id := range []string{a, b, c} {
		loc := fixtureID(30 + i)
		fixtureAdmission(t, ctx, run, operationRef{store, fixtureID(10002 + 2*i), actor}, locationIntent{loc})
		fixtureAdmission(t, ctx, run, operationRef{store, fixtureID(10003 + 2*i), actor}, openStockIntent{id, item, loc})
	}
	fixtureAdmission(t, ctx, run, operationRef{storeB, fixtureID(10002), actorB}, openStockIntent{foreign, item, location})
	// Synthetic Store identities, but all physical quantities enter through
	// the same attributed receipt writer used by other fixtures.
	adjust := func(n int, s, owner, stock, kind string, units int64) {
		t.Helper()
		var revision int64
		if kind == "correct" {
			if e := admin.QueryRow(ctx, "SELECT revision FROM dsh.stock WHERE store_id=$1 AND id=$2", s, stock).Scan(&revision); e != nil {
				t.Fatal(e)
			}
		}
		got, e := adjustStock(ctx, run, adjustmentRequest{storeID: s, actorID: owner, operationID: fixtureID(n), kind: kind, intent: adjustmentIntent{StockID: stock, Units: units, ExpectedRevision: revision, Evidence: "synthetic physical evidence"}})
		if e != nil || got != (reservationResult{Outcome: "committed"}) {
			t.Fatalf("fixture movement %#v %v", got, e)
		}
	}
	for i, id := range []string{a, b, c} {
		adjust(90+i, store, actor, id, "receive", 1000)
	}
	adjust(93, storeB, actorB, foreign, "receive", 1000)
	sqlDenied(run, "42501", "UPDATE dsh.stock SET on_hand=2000 WHERE store_id=$1 AND id=$2", store, a)
	sqlDenied(admin, "42501", "UPDATE dsh.stock SET on_hand=2000 WHERE store_id=$1 AND id=$2", store, a)
	sqlDenied(run, "23514", "UPDATE dsh.stock SET id=$3 WHERE store_id=$1 AND id=$2", store, a, fixtureID(94))
	const admissionSQL = "INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome) VALUES($1,$2,$3,$4,$5::jsonb,'committed')"
	sqlDenied(run, "23514", admissionSQL, store, fixtureID(10010), actor, "create_item", fmt.Sprintf("{\"ItemID\":%q,\"CanonicalUnit\":\"mg\",\"Increment\":1,\"Limit\":100,\"Units\":{\"bad\":{\"Numerator\":1,\"Denominator\":0}}}", fixtureID(10011)))
	sqlDenied(run, "23503", admissionSQL, storeB, fixtureID(10010), actorB, "open_stock", fmt.Sprintf("{\"StockID\":%q,\"ItemID\":%q,\"LocationID\":%q}", fixtureID(21), item, fixtureID(30)))
	sqlDenied(run, "23505", admissionSQL, store, fixtureID(10012), actor, "open_stock", fmt.Sprintf("{\"StockID\":%q,\"ItemID\":%q,\"LocationID\":%q}", fixtureID(22), item, fixtureID(30)))
	sqlDenied(admin, "42501", "INSERT INTO dsh.inventory_unit(store_id,item_id,canonical_unit,unit,numerator,denominator) VALUES($1,$2,'mg','kg',1000000,1)", store, item)
	sqlDenied(admin, "55000", "UPDATE dsh.inventory_unit SET numerator=2 WHERE store_id=$1", store)
	sqlDenied(admin, "55000", "DELETE FROM dsh.inventory_unit WHERE store_id=$1", store)
	sqlDenied(admin, "42501", "INSERT INTO dsh.stock(store_id,id,item_id,location_id) VALUES($1,$2,$3,$4)", store, fixtureID(22), item, location)
	sqlDenied(admin, "55000", "UPDATE dsh.inventory_item SET increment=2 WHERE store_id=$1 AND id=$2", store, item)
	sqlDenied(run, "42501", "DELETE FROM dsh.inventory_operation")
	sqlDenied(run, "42501", "UPDATE dsh.inventory_unit SET numerator=2")
	t.Log("native schema, foreign-key isolation, uniqueness and restricted writer checks passed")

	line := func(id, stock, amount, unit string) DemandLine {
		return DemandLine{LineID: id, StockID: stock, Amount: amount, Unit: unit}
	}
	req := func(n int, lines ...DemandLine) reservationRequest {
		return reservationRequest{storeID: store, operationID: fixtureID(n), actorID: actor, lines: lines}
	}
	wantErr := func(r reservationRequest, want error) {
		t.Helper()
		_, err := reserve(ctx, run, r)
		if !errors.Is(err, want) {
			t.Fatalf("want %v, got %v", want, err)
		}
	}
	wantResult := func(conn *pgx.Conn, r reservationRequest, outcome, reason string) {
		t.Helper()
		got, err := reserve(ctx, conn, r)
		if err != nil || got != (reservationResult{Outcome: outcome, Reason: reason}) {
			t.Fatalf("reservation result %#v %v, want %s/%s", got, err, outcome, reason)
		}
	}
	checkStock := func(id string, want int64) {
		t.Helper()
		var reserved, lines, effects int64
		err := admin.QueryRow(ctx, `SELECT reserved,
		(SELECT coalesce(sum(remaining_units),0)::bigint FROM dsh.reservation r WHERE (r.store_id,r.stock_id)=(s.store_id,s.id)),
		(SELECT coalesce(sum(reserved_delta),0)::bigint FROM dsh.stock_effect e WHERE (e.store_id,e.stock_id)=(s.store_id,s.id))
		FROM dsh.stock s WHERE store_id=$1 AND id=$2`, store, id).Scan(&reserved, &lines, &effects)
		if err != nil || reserved != want || lines != want || effects != want {
			t.Fatalf("stock %s: reserved=%d lines=%d effects=%d err=%v want=%d", id, reserved, lines, effects, err, want)
		}
	}
	checkCount := func(sql string, want int) {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, sql).Scan(&n); err != nil || n != want {
			t.Fatalf("count=%d want=%d err=%v", n, want, err)
		}
	}
	bad := req(100, line("x", a, "1", "mg"))
	bad.actorID = actorB
	wantErr(bad, errAuthority)
	wantErr(req(101, line("x", foreign, "1", "mg")), errStockReference)
	wantErr(req(102, line("x", a, "-1", "mg")), ErrQuantity)
	wantErr(req(103, line("x", a, "1", "unknown")), ErrQuantity)
	bad = req(104, line("x", a, "1", "mg"))
	bad.operationID = "not-a-uuid"
	wantErr(bad, ErrDemand)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve'", 0)
	rejected := req(110, line("first", a, "700", "mg"), line("second", a, "0.7", "g"))
	wantResult(run, rejected, "rejected", "insufficient_stock")
	checkStock(a, 0)
	wantResult(run, req(111, line("x", a, "200", "mg"), line("y", b, "1100", "mg")), "rejected", "insufficient_stock")
	checkStock(a, 0)
	checkStock(b, 0)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve' AND outcome='rejected'", 2)
	checkCount("SELECT count(*) FROM dsh.reservation", 0)
	sqlDenied(run, "42501", "INSERT INTO dsh.reservation(store_id,operation_id,line_id,stock_id,original_units,remaining_units) VALUES($1,$2,'rejected-effect',$3,1,1)", store, fixtureID(110), a)
	sqlDenied(run, "23503", "INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,on_hand_delta,reserved_delta) VALUES($1,$2,$3,0,1)", store, fixtureID(110), a)

	// Read a rejected outcome through a fresh connection after the count has
	// changed. Equivalent units/order cannot re-evaluate the original decision.
	adjust(95, store, actor, a, "receive", 1000)
	wantResult(other, req(110, line("second", a, "700", "mg"), line("first", a, "0.700", "g")), "rejected", "insufficient_stock")
	wantErr(req(110, line("first", a, "1", "mg")), errIntentConflict)
	wantErr(req(110, line("first", a, "700", "mg"), line("second", foreign, "700", "mg")), errIntentConflict)
	wantErr(req(110, line("first", a, "700", "mg"), line("second", a, "700", "unknown")), errIntentConflict)
	checkStock(a, 0)
	adjust(96, store, actor, a, "correct", 1000)
	t.Log("authorized durable rejections, no partial stock effects, replay and conflict passed")
	accepted := req(120, line("first", a, "400", "mg"), line("second", a, "0.3", "g"), line("third", b, "200", "mg"))
	wantResult(run, accepted, "committed", "")
	wantResult(other, accepted, "committed", "")
	wantErr(req(120, line("first", a, "400", "mg"), line("second", a, "0.3", "g"), line("third", fixtureID(999), "200", "mg")), errIntentConflict)
	// No business-state validation or mutation for a conflicting kind.
	_, e := adjustStock(ctx, other, adjustmentRequest{storeID: store, operationID: accepted.operationID, actorID: actor, kind: "receive", intent: adjustmentIntent{StockID: fixtureID(999), Units: 1, Evidence: "conflicting identity"}})
	if !errors.Is(e, errIntentConflict) {
		t.Fatalf("reserve/receive identity conflict: %v", e)
	}
	checkStock(a, 700)
	checkStock(b, 200)
	sqlDenied(run, "42501", "UPDATE dsh.reservation SET remaining_units=remaining_units-1 WHERE store_id=$1 AND operation_id=$2 AND line_id='first'", store, accepted.operationID)
	// A committed reservation identity cannot acquire an unmatched movement.
	sqlDenied(run, "23514", "INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,operation_kind,on_hand_delta,reserved_delta) VALUES($1,$2,$3,'reserve',0,5)", store, accepted.operationID, c)
	checkStock(c, 0)
	checkStock(a, 700)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve' AND outcome='committed'", 1)
	checkCount("SELECT count(*) FROM dsh.reservation", 3)
	// Force a database failure after operation and counter/effect inserts.
	// No product check is weakened; the added test constraint only rejects.
	exec(admin, "ALTER TABLE dsh.reservation ADD CONSTRAINT test_failure_only CHECK (line_id <> 'force-error')")
	_, err := reserve(ctx, run, req(121, line("force-error", b, "100", "mg")))
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23514" || pe.ConstraintName != "test_failure_only" {
		t.Fatalf("expected injected write failure, got %v", err)
	}
	checkStock(b, 200)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve'", 3)
	exec(admin, "ALTER TABLE dsh.reservation DROP CONSTRAINT test_failure_only")
	t.Log("committed batch, fresh-connection replay and native transaction rollback passed")

	// Hold the real stock rows, start independent connections, and observe
	// both waiting for a PostgreSQL lock before releasing the fixture lock.
	type response struct {
		result reservationResult
		err    error
	}
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "inventory-observer")
	compete := func(ids []string, requests [2]reservationRequest) [2]response {
		t.Helper()
		lock, e := admin.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		defer lock.Rollback(context.Background())
		for _, id := range ids {
			if _, e = lock.Exec(ctx, "SELECT id FROM dsh.stock WHERE store_id=$1 AND id=$2 FOR UPDATE", store, id); e != nil {
				t.Fatal(e)
			}
		}
		done := make(chan response, 2)
		for i, conn := range []*pgx.Conn{run, other} {
			r := requests[i]
			go func() { v, e := reserve(ctx, conn, r); done <- response{v, e} }()
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			var waiting int
			e = observer.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE application_name IN ('inventory-writer','inventory-writer-other') AND wait_event_type='Lock'`).Scan(&waiting)
			if e != nil {
				t.Fatal(e)
			}
			if waiting == 2 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("two independent lock waits not observed")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if e = lock.Commit(ctx); e != nil {
			t.Fatal(e)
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
	committed, rejectedCount := 0, 0
	for _, r := range compete([]string{c}, [2]reservationRequest{req(130, line("race", c, "700", "mg")), req(131, line("race", c, "700", "mg"))}) {
		if r.err != nil {
			t.Fatal(r.err)
		}
		switch r.result.Outcome {
		case "committed":
			committed++
		case "rejected":
			if r.result.Reason != "insufficient_stock" {
				t.Fatal(r.result)
			}
			rejectedCount++
		default:
			t.Fatal(r.result)
		}
	}
	if committed != 1 || rejectedCount != 1 {
		t.Fatalf("concurrent results %d/%d", committed, rejectedCount)
	}
	checkStock(c, 700)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve' AND outcome='committed'", 2)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve' AND outcome='rejected'", 3)
	t.Log("cross-connection lock wait, competing reservation and conservation passed")

	// Exact concurrent replay of one identity must create a single effect.
	same := req(140, line("same", c, "100", "mg"))
	for _, r := range compete([]string{c}, [2]reservationRequest{same, same}) {
		if r.err != nil || r.result.Outcome != "committed" {
			t.Fatalf("concurrent replay: %#v", r)
		}
	}
	checkStock(c, 800)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve' AND outcome='committed'", 3)
	// Different stock sets can race for one identity without sharing the
	// physical row lock. The unique operation key must resolve the conflict.
	wins, conflicts := 0, 0
	for _, r := range compete([]string{a, b}, [2]reservationRequest{req(141, line("same", a, "100", "mg")), req(141, line("same", b, "100", "mg"))}) {
		if errors.Is(r.err, errIntentConflict) {
			conflicts++
			continue
		}
		if r.err != nil || r.result.Outcome != "committed" {
			t.Fatalf("identity collision: %#v", r)
		}
		wins++
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("identity collision %d/%d", wins, conflicts)
	}
	var aHeld, bHeld int64
	if err = admin.QueryRow(ctx, "SELECT reserved FROM dsh.stock WHERE store_id=$1 AND id=$2", store, a).Scan(&aHeld); err != nil {
		t.Fatal(err)
	}
	if err = admin.QueryRow(ctx, "SELECT reserved FROM dsh.stock WHERE store_id=$1 AND id=$2", store, b).Scan(&bHeld); err != nil {
		t.Fatal(err)
	}
	if !((aHeld == 800 && bHeld == 200) || (aHeld == 700 && bHeld == 300)) {
		t.Fatalf("identity collision stocks %d/%d", aHeld, bHeld)
	}
	checkStock(a, aHeld)
	checkStock(b, bHeld)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve' AND outcome='committed'", 4)
	t.Log("concurrent exact replay and conflicting identity across distinct stocks passed")
	exec(admin, "UPDATE dsh.store SET owner_person_id=$2 WHERE id=$1", store, actorB)
	wantErr(accepted, errAuthority)
	checkCount("SELECT count(*) FROM dsh.inventory_operation WHERE kind='reserve'", 7)
	checkStock(a, aHeld)
	checkStock(b, bHeld)
	checkStock(c, 800)
	t.Log("local Store ownership change denies prior actor replay and preserves effects")
	exerciseLifecycle(t, ctx, admin, run, other)
	exerciseCatalogue(t, ctx, admin, run, other)
	exerciseCatalogueCommands(t, ctx, admin, run, other)
	exercisePrices(t, ctx, admin, run, other)
	exerciseAdmission(t, ctx, admin, run, other)
	exerciseTransfer(t, ctx, admin, run, other)
	exerciseOutcomeReadback(t, ctx, admin, run, other)
	exerciseOperationIntegrity(t, ctx, admin, run)
	// Check every Store and physical identity, not just selected fixtures.
	checkCount(`SELECT count(*) FROM dsh.stock s WHERE
		on_hand<>(SELECT coalesce(sum(on_hand_delta),0) FROM dsh.stock_effect e WHERE (e.store_id,e.stock_id)=(s.store_id,s.id))
		OR reserved<>(SELECT coalesce(sum(reserved_delta),0) FROM dsh.stock_effect e WHERE (e.store_id,e.stock_id)=(s.store_id,s.id))
		OR reserved<>(SELECT coalesce(sum(remaining_units),0) FROM dsh.reservation r WHERE (r.store_id,r.stock_id)=(s.store_id,s.id))`, 0)
	t.Log("all stock identities conserved against immutable movements and live obligations")
}
