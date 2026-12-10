//go:build integration

package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/catalogue"
	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func exerciseAdmission(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	s, b, a, actorB := fixtureID(600), fixtureID(601), fixtureID(602), fixtureID(603)
	for _, x := range []struct{ id, actor string }{{s, a}, {b, actorB}} {
		got, e := store.CreateDraft(ctx, run, x.actor, store.DraftIntent{StoreID: x.id, OperationID: fixtureID(604), Name: "Admission test", Relation: "DIRECT"})
		if e != nil || got != x.id {
			t.Fatalf("store %s %v", got, e)
		}
	}
	req := func(n int) admissionRequest {
		return admissionRequest{storeID: s, actorID: a, operationID: fixtureID(n)}
	}
	want := func(got reservationResult, e error, outcome, reason string) {
		t.Helper()
		if e != nil || got != (reservationResult{Outcome: outcome, Reason: reason}) {
			t.Fatalf("admission %#v %v, want %s/%s", got, e, outcome, reason)
		}
	}
	count := func(sql string, n int, args ...any) {
		t.Helper()
		var got int
		if e := admin.QueryRow(ctx, sql, args...).Scan(&got); e != nil || got != n {
			t.Fatalf("count %d want %d: %v", got, n, e)
		}
	}
	denySQL := func(state, sql string, args ...any) {
		t.Helper()
		_, e := run.Exec(ctx, sql, args...)
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != state {
			t.Fatalf("expected %s got %v", state, e)
		}
	}
	item, loc, stock := fixtureID(610), fixtureID(611), fixtureID(612)
	i := itemIntent{ItemID: item, CanonicalUnit: "mg", Increment: 5, Limit: 100000, Units: map[string]Scale{"g": {Numerator: 1000, Denominator: 1}}}
	open := openStockIntent{StockID: stock, ItemID: item, LocationID: loc}
	r, e := openStock(ctx, run, req(620), open)
	want(r, e, "rejected", "reference_unavailable")
	bad := i
	bad.Units = map[string]Scale{"mg": {1, 1}}
	_, e = createItem(ctx, run, req(621), bad)
	if !errors.Is(e, ErrPolicy) {
		t.Fatalf("duplicate canonical unit %v", e)
	}
	bad = i
	bad.Units = map[string]Scale{"g": {1, 0}}
	_, e = createItem(ctx, run, req(621), bad)
	if !errors.Is(e, ErrPolicy) {
		t.Fatalf("zero ratio %v", e)
	}
	bad = i
	bad.CanonicalUnit = "m\ng"
	_, e = createItem(ctx, run, req(621), bad)
	if !errors.Is(e, ErrPolicy) {
		t.Fatalf("invalid name %v", e)
	}
	count("SELECT count(*) FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2", 0, s, fixtureID(621))
	// Revoke one existing synthetic grant to induce failure after the item
	// and command insert. The outer transaction must leave neither row.
	var role string
	var hasInsert bool
	if e = run.QueryRow(ctx, "SELECT current_user,has_table_privilege(current_user,'dsh.inventory_unit','INSERT')").Scan(&role, &hasInsert); e != nil || !hasInsert {
		t.Fatal("expected isolated runtime unit INSERT grant")
	}
	roleSQL := pgx.Identifier{role}.Sanitize()
	if _, e = admin.Exec(ctx, "REVOKE INSERT ON dsh.inventory_unit FROM "+roleSQL); e != nil {
		t.Fatal(e)
	}
	_, e = createItem(ctx, run, req(627), i)
	_, grantErr := admin.Exec(ctx, "GRANT INSERT ON dsh.inventory_unit TO "+roleSQL)
	if grantErr != nil {
		t.Fatal(grantErr)
	}
	var failure *pgconn.PgError
	if !errors.As(e, &failure) || failure.Code != "42501" {
		t.Fatalf("admission rollback error %v", e)
	}
	count("SELECT count(*) FROM dsh.inventory_operation WHERE store_id=$1 AND id=$2", 0, s, fixtureID(627))
	count("SELECT count(*) FROM dsh.inventory_item WHERE store_id=$1 AND id=$2", 0, s, item)
	r, e = createItem(ctx, run, req(621), i)
	want(r, e, "committed", "")
	r, e = createItem(ctx, other, req(621), i)
	want(r, e, "committed", "")
	bad = i
	bad.Increment = 10
	_, e = createItem(ctx, other, req(621), bad)
	if !errors.Is(e, errIntentConflict) {
		t.Fatalf("changed item intent %v", e)
	}
	r, e = createItem(ctx, run, req(622), i)
	want(r, e, "rejected", "identity_conflict")
	r, e = createLocation(ctx, run, req(623), locationIntent{loc})
	want(r, e, "committed", "")
	r, e = createLocation(ctx, other, req(623), locationIntent{loc})
	want(r, e, "committed", "")
	_, e = createLocation(ctx, other, req(621), locationIntent{fixtureID(613)})
	if !errors.Is(e, errIntentConflict) {
		t.Fatalf("cross-kind operation identity %v", e)
	}
	r, e = openStock(ctx, other, req(620), open)
	want(r, e, "rejected", "reference_unavailable")
	r, e = openStock(ctx, run, req(624), open)
	want(r, e, "committed", "")
	r, e = openStock(ctx, other, req(624), open)
	want(r, e, "committed", "")
	count("SELECT count(*) FROM dsh.stock WHERE store_id=$1 AND id=$2 AND on_hand=0 AND reserved=0 AND revision=1", 1, s, stock)
	count("SELECT count(*) FROM dsh.stock_effect WHERE store_id=$1", 0, s)
	count("SELECT count(*) FROM dsh.inventory_unit WHERE store_id=$1 AND item_id=$2 AND unit='g' AND numerator=1000 AND denominator=1", 1, s, item)
	// Runtime may open stock identity, never set opening quantities.
	denySQL("42501", "INSERT INTO dsh.stock(store_id,id,item_id,location_id,on_hand) VALUES($1,$2,$3,$4,100)", s, fixtureID(614), item, loc)
	denySQL("42501", "UPDATE dsh.inventory_unit SET numerator=2 WHERE store_id=$1", s)
	duplicate := open
	duplicate.StockID = fixtureID(615)
	r, e = openStock(ctx, run, req(625), duplicate)
	want(r, e, "rejected", "identity_conflict")
	foreignReq := admissionRequest{storeID: b, actorID: actorB, operationID: fixtureID(626)}
	r, e = openStock(ctx, run, foreignReq, open)
	want(r, e, "rejected", "reference_unavailable")
	foreignReq.actorID = a
	_, e = createItem(ctx, run, foreignReq, i)
	if !errors.Is(e, errAuthority) {
		t.Fatalf("foreign authority %v", e)
	}
	foreignReq.actorID = actorB
	foreignReq.operationID = fixtureID(621)
	r, e = createItem(ctx, run, foreignReq, i)
	want(r, e, "committed", "")
	// Actual catalogue and inventory consumers use the admitted identities.
	p, v := fixtureID(630), fixtureID(631)
	cr, ce := catalogue.CreatePrivateProduct(ctx, run, s, a, fixtureID(632), catalogue.ProductIntent{ProductID: p, Name: "Admission item", VariantID: v, VariantName: "Default"})
	if ce != nil || cr.Outcome != "committed" {
		t.Fatalf("product %#v %v", cr, ce)
	}
	cr, ce = catalogue.CreateOffer(ctx, run, s, a, fixtureID(633), catalogue.OfferIntent{OfferID: fixtureID(634), VariantID: v, SKU: "ADMIT", StockMode: "finite", ItemID: item})
	if ce != nil || cr.Outcome != "committed" {
		t.Fatalf("offer %#v %v", cr, ce)
	}
	r, e = adjustStock(ctx, run, adjustmentRequest{storeID: s, actorID: a, operationID: fixtureID(635), kind: "receive", intent: adjustmentIntent{StockID: stock, Units: 1000, Evidence: "synthetic receipt"}})
	want(r, e, "committed", "")
	r, e = reserve(ctx, other, reservationRequest{storeID: s, actorID: a, operationID: fixtureID(636), lines: []DemandLine{{LineID: "one", StockID: stock, Amount: "0.7", Unit: "g"}}})
	want(r, e, "committed", "")
	count("SELECT count(*) FROM dsh.stock WHERE store_id=$1 AND id=$2 AND on_hand=1000 AND reserved=700", 1, s, stock)
	count("SELECT count(*) FROM dsh.stock_effect WHERE store_id=$1", 2, s)
	r, e = openStock(ctx, other, req(624), open)
	want(r, e, "committed", "")
	count("SELECT count(*) FROM dsh.stock WHERE store_id=$1 AND id=$2 AND on_hand=1000 AND reserved=700", 1, s, stock)
	// Competing real writers for the same pair in another new location.
	loc2 := fixtureID(640)
	r, e = createLocation(ctx, run, req(641), locationIntent{loc2})
	want(r, e, "committed", "")
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "admission-observer")
	var pid1, pid2 int32
	if e = run.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid1); e != nil {
		t.Fatal(e)
	}
	if e = other.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid2); e != nil {
		t.Fatal(e)
	}
	lock, e := admin.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(context.Background())
	if _, e = lock.Exec(ctx, "SELECT id FROM dsh.store WHERE id=$1 FOR NO KEY UPDATE", s); e != nil {
		t.Fatal(e)
	}
	type response struct {
		r reservationResult
		e error
	}
	done := make(chan response, 2)
	for j, c := range []*pgx.Conn{run, other} {
		go func(j int, c *pgx.Conn) {
			r, e := openStock(ctx, c, req(642+j), openStockIntent{StockID: fixtureID(644 + j), ItemID: item, LocationID: loc2})
			done <- response{r, e}
		}(j, c)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if e = observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid IN ($1,$2) AND wait_event_type='Lock'", pid1, pid2).Scan(&waiting); e != nil {
			t.Fatal(e)
		}
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("admission lock waits not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if e = lock.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	wins, losses := 0, 0
	for range 2 {
		select {
		case x := <-done:
			if x.e != nil {
				t.Fatal(x.e)
			}
			switch x.r {
			case reservationResult{Outcome: "committed"}:
				wins++
			case reservationResult{Outcome: "rejected", Reason: "identity_conflict"}:
				losses++
			default:
				t.Fatal(x.r)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("open race %d/%d", wins, losses)
	}
	count("SELECT count(*) FROM dsh.stock WHERE store_id=$1 AND item_id=$2 AND location_id=$3 AND on_hand=0 AND reserved=0", 1, s, item, loc2)
	if _, e = admin.Exec(ctx, "UPDATE dsh.store SET owner_person_id=$2 WHERE id=$1", s, actorB); e != nil {
		t.Fatal(e)
	}
	_, e = openStock(ctx, other, req(624), open)
	if !errors.Is(e, errAuthority) {
		t.Fatalf("revoked replay %v", e)
	}
	count("SELECT count(*) FROM dsh.inventory_item WHERE store_id=$1", 1, s)
	t.Log("actual item/measure, location and empty stock identity admission, durable rejection, exact replay, Store isolation, concurrent pair claim and existing catalogue/receipt/reserve consumers passed")
}
