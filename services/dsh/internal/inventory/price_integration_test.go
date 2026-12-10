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

func exercisePrices(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	s, actor, item, offer := fixtureID(500), fixtureID(501), fixtureID(502), fixtureID(503)
	draft := store.DraftIntent{StoreID: s, OperationID: fixtureID(504), Name: "Price test", Relation: "DIRECT"}
	if id, e := store.CreateDraft(ctx, run, actor, draft); e != nil || id != s {
		t.Fatalf("store %q %v", id, e)
	}
	want := func(r catalogue.Result, e error, outcome, reason string) {
		t.Helper()
		if e != nil || r != (catalogue.Result{Outcome: outcome, Reason: reason}) {
			t.Fatalf("price result %#v %v, want %s/%s", r, e, outcome, reason)
		}
	}
	p, v := fixtureID(505), fixtureID(506)
	r, e := catalogue.CreatePrivateProduct(ctx, run, s, actor, fixtureID(507), catalogue.ProductIntent{ProductID: p, Name: "Measured", VariantID: v, VariantName: "Regular"})
	want(r, e, "committed", "")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := admin.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("INSERT INTO dsh.inventory_item(store_id,id,canonical_unit,increment,quantity_limit) VALUES($1,$2,'mg',5,1000000)", s, item)
	r, e = catalogue.CreateOffer(ctx, run, s, actor, fixtureID(508), catalogue.OfferIntent{OfferID: offer, VariantID: v, SKU: "MEASURE", StockMode: "finite", ItemID: item})
	want(r, e, "committed", "")
	count := func(sql string, n int, args ...any) {
		t.Helper()
		var got int
		if e := admin.QueryRow(ctx, sql, args...).Scan(&got); e != nil || got != n {
			t.Fatalf("count %d want %d: %v", got, n, e)
		}
	}
	count("SELECT count(*) FROM dsh.offer_price WHERE store_id=$1", 0, s)
	// Synthetic trusted-owner snapshot, not a real admitted currency.
	policy := catalogue.CurrencyAdmission{Code: "TST", PolicyID: fixtureID(510), Version: 1, Scale: 2, MaxMinor: 100000, Admitted: true}
	base := catalogue.PriceIntent{OfferID: offer, Currency: policy.Code, CurrencyPolicyID: policy.PolicyID, CurrencyPolicyVersion: 1, AmountMinor: 0, CanonicalUnit: "mg", MeasureVersion: 1, BasisQuanta: 1000}
	set := func(conn *pgx.Conn, n int, i catalogue.PriceIntent, ad *catalogue.CurrencyAdmission, outcome, reason string) {
		t.Helper()
		r, e := catalogue.SetDraftPrice(ctx, conn, s, actor, fixtureID(n), i, ad)
		want(r, e, outcome, reason)
	}
	_, e = catalogue.SetDraftPrice(ctx, run, s, actor, fixtureID(511), base, nil)
	if !errors.Is(e, catalogue.ErrCurrencyUnresolved) {
		t.Fatalf("unresolved currency %v", e)
	}
	count("SELECT count(*) FROM dsh.catalogue_operation WHERE store_id=$1 AND id=$2", 0, s, fixtureID(511))
	bad := base
	bad.AmountMinor = -1
	_, e = catalogue.SetDraftPrice(ctx, run, s, actor, fixtureID(512), bad, &policy)
	if !errors.Is(e, catalogue.ErrInput) {
		t.Fatalf("negative price %v", e)
	}
	bad = base
	bad.Currency = "tst"
	_, e = catalogue.SetDraftPrice(ctx, run, s, actor, fixtureID(512), bad, &policy)
	if !errors.Is(e, catalogue.ErrInput) {
		t.Fatalf("invalid currency %v", e)
	}
	denied := policy
	denied.Admitted = false
	set(run, 513, base, &denied, "rejected", "currency_unavailable")
	set(other, 513, base, &policy, "rejected", "currency_unavailable")
	bad = base
	bad.AmountMinor = 100001
	set(run, 514, bad, &policy, "rejected", "amount_limit")
	bad = base
	bad.BasisQuanta = 1001
	set(run, 515, bad, &policy, "rejected", "incompatible_measure")
	bad = base
	bad.CanonicalUnit = "g"
	set(run, 516, bad, &policy, "rejected", "incompatible_measure")
	bad = base
	bad.MeasureVersion = 2
	set(run, 517, bad, &policy, "rejected", "incompatible_measure")
	set(run, 511, base, &policy, "committed", "")
	set(other, 511, base, nil, "committed", "")
	count("SELECT count(*) FROM dsh.offer_price WHERE store_id=$1 AND amount_minor=0", 1, s)
	second := base
	second.ExpectedRevision = 1
	second.AmountMinor = 1500
	set(run, 518, second, &policy, "committed", "")
	set(other, 518, second, nil, "committed", "")
	set(other, 519, base, &policy, "rejected", "stale_price")
	changed := second
	changed.AmountMinor = 1600
	_, e = catalogue.SetDraftPrice(ctx, run, s, actor, fixtureID(518), changed, &policy)
	if !errors.Is(e, catalogue.ErrConflict) {
		t.Fatalf("changed price intent %v", e)
	}
	var amount, basis int64
	if e = admin.QueryRow(ctx, "SELECT amount_minor,basis_quanta FROM dsh.offer_price WHERE store_id=$1 AND offer_id=$2 AND revision=2", s, offer).Scan(&amount, &basis); e != nil {
		t.Fatal(e)
	}
	total, e := catalogue.ExactSubtotal(amount, basis, 700, policy.MaxMinor)
	if e != nil || total != 1050 {
		t.Fatalf("readback subtotal %d %v", total, e)
	}
	// Competing writers based on the same version: exactly one new revision.
	lock, e := admin.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(context.Background())
	if _, e = lock.Exec(ctx, "SELECT id FROM dsh.store WHERE id=$1 FOR NO KEY UPDATE", s); e != nil {
		t.Fatal(e)
	}
	type response struct {
		r catalogue.Result
		e error
	}
	done := make(chan response, 2)
	for j, c := range []*pgx.Conn{run, other} {
		go func(j int, c *pgx.Conn) {
			i := second
			i.ExpectedRevision = 2
			i.AmountMinor = 2000 + int64(j)
			r, e := catalogue.SetDraftPrice(ctx, c, s, actor, fixtureID(520+j), i, &policy)
			done <- response{r, e}
		}(j, c)
	}
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "price-observer")
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if e = observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE application_name IN ('inventory-writer','inventory-writer-other') AND wait_event_type='Lock'").Scan(&waiting); e != nil {
			t.Fatal(e)
		}
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("price lock waits not observed")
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
			case catalogue.Result{Outcome: "committed"}:
				wins++
			case catalogue.Result{Outcome: "rejected", Reason: "stale_price"}:
				losses++
			default:
				t.Fatal(x.r)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("price race %d/%d", wins, losses)
	}
	count("SELECT count(*) FROM dsh.offer_price WHERE store_id=$1", 3, s)
	count("SELECT count(*) FROM dsh.offer_price WHERE store_id=$1 AND revision=1 AND amount_minor=0", 1, s)
	count("SELECT count(*) FROM dsh.offer_price WHERE store_id=$1 AND revision=2 AND amount_minor=1500", 1, s)
	_, e = run.Exec(ctx, "UPDATE dsh.offer_price SET amount_minor=5 WHERE store_id=$1", s)
	var pe *pgconn.PgError
	if !errors.As(e, &pe) || pe.Code != "42501" {
		t.Fatalf("history update denial %v", e)
	}
	_, e = catalogue.SetDraftPrice(ctx, run, s, fixtureID(3), fixtureID(511), base, &policy)
	if !errors.Is(e, store.ErrAuthority) {
		t.Fatalf("unauthorized result %v", e)
	}
	count("SELECT count(*) FROM dsh.stock WHERE store_id=$1", 0, s)
	t.Log("draft price missing/zero, unresolved currency, immutable history, exact subtotal, durable rejection, concurrent revision conflict and authorization passed")
}
