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
)

func exerciseCatalogueCommands(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	a, b, actor, actorB := fixtureID(400), fixtureID(401), fixtureID(402), fixtureID(403)
	for _, s := range []struct{ id, actor string }{{a, actor}, {b, actorB}} {
		i := store.DraftIntent{StoreID: s.id, OperationID: fixtureID(404), Name: "Catalogue commands", Relation: "DIRECT"}
		if got, e := store.CreateDraft(ctx, run, s.actor, i); e != nil || got != s.id {
			t.Fatalf("draft %q %v", got, e)
		}
	}
	want := func(r catalogue.Result, e error, outcome, reason string) {
		t.Helper()
		if e != nil || r != (catalogue.Result{Outcome: outcome, Reason: reason}) {
			t.Fatalf("result %#v %v, want %s/%s", r, e, outcome, reason)
		}
	}
	count := func(sql string, n int, args ...any) {
		t.Helper()
		var got int
		if e := admin.QueryRow(ctx, sql, args...).Scan(&got); e != nil || got != n {
			t.Fatalf("count %d want %d: %v", got, n, e)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := admin.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	p, v, v2 := fixtureID(410), fixtureID(411), fixtureID(412)
	i := catalogue.ProductIntent{ProductID: p, Name: "منتج خاص", VariantID: v, VariantName: "أساسي"}
	r, e := catalogue.CreatePrivateProduct(ctx, run, a, actor, fixtureID(420), i)
	want(r, e, "committed", "")
	r, e = catalogue.CreatePrivateProduct(ctx, other, a, actor, fixtureID(420), i)
	want(r, e, "committed", "")
	i.Name = "Changed"
	_, e = catalogue.CreatePrivateProduct(ctx, run, a, actor, fixtureID(420), i)
	if !errors.Is(e, catalogue.ErrConflict) {
		t.Fatalf("changed intent %v", e)
	}
	// A conflicting first variant rolls back the new product via savepoint.
	bad := catalogue.ProductIntent{ProductID: fixtureID(413), Name: "Incomplete", VariantID: v, VariantName: "Collision"}
	r, e = catalogue.CreatePrivateProduct(ctx, run, a, actor, fixtureID(421), bad)
	want(r, e, "rejected", "identity_conflict")
	count("SELECT count(*) FROM dsh.product WHERE id=$1", 0, bad.ProductID)
	r, e = catalogue.CreatePrivateProduct(ctx, other, a, actor, fixtureID(421), bad)
	want(r, e, "rejected", "identity_conflict")
	r, e = catalogue.AddPrivateVariant(ctx, run, a, actor, fixtureID(422), catalogue.VariantIntent{ProductID: p, VariantID: v2, Name: "Large"})
	want(r, e, "committed", "")
	r, e = catalogue.AddPrivateVariant(ctx, run, b, actorB, fixtureID(423), catalogue.VariantIntent{ProductID: p, VariantID: fixtureID(414), Name: "Foreign"})
	want(r, e, "rejected", "reference_unavailable")
	r, e = catalogue.AddPrivateVariant(ctx, run, a, actor, fixtureID(424), catalogue.VariantIntent{ProductID: fixtureID(330), VariantID: fixtureID(414), Name: "Shared edit"})
	want(r, e, "rejected", "reference_unavailable")
	_, e = catalogue.AddPrivateVariant(ctx, run, a, actorB, fixtureID(425), catalogue.VariantIntent{ProductID: p, VariantID: fixtureID(414), Name: "Unauthorized"})
	if !errors.Is(e, store.ErrAuthority) {
		t.Fatalf("foreign actor %v", e)
	}
	count("SELECT count(*) FROM dsh.catalogue_operation WHERE store_id=$1 AND id=$2", 0, a, fixtureID(425))
	// One absent item produces a durable rejection. Creating the item
	// later must not change the outcome under the original identity.
	item := fixtureID(430)
	offer := catalogue.OfferIntent{OfferID: fixtureID(431), VariantID: v, SKU: "A", StockMode: "finite", ItemID: item}
	r, e = catalogue.CreateOffer(ctx, run, a, actor, fixtureID(440), offer)
	want(r, e, "rejected", "reference_unavailable")
	fixtureAdmission(t, ctx, run, operationRef{a, fixtureID(10000), actor}, itemIntent{ItemID: item, CanonicalUnit: "mg", Increment: 1, Limit: 1000})
	r, e = catalogue.CreateOffer(ctx, other, a, actor, fixtureID(440), offer)
	want(r, e, "rejected", "reference_unavailable")
	r, e = catalogue.CreateOffer(ctx, run, a, actor, fixtureID(441), offer)
	want(r, e, "committed", "")
	r, e = catalogue.CreateOffer(ctx, other, a, actor, fixtureID(441), offer)
	want(r, e, "committed", "")
	foreign := offer
	foreign.OfferID = fixtureID(432)
	foreign.SKU = "Foreign"
	r, e = catalogue.CreateOffer(ctx, run, b, actorB, fixtureID(442), foreign)
	want(r, e, "rejected", "reference_unavailable")
	shared := catalogue.OfferIntent{OfferID: fixtureID(433), VariantID: fixtureID(332), SKU: "A", StockMode: "availability_only"}
	r, e = catalogue.CreateOffer(ctx, run, b, actorB, fixtureID(443), shared)
	want(r, e, "committed", "")
	foreign = shared
	foreign.OfferID = fixtureID(434)
	foreign.StockMode = "finite"
	foreign.ItemID = item
	r, e = catalogue.CreateOffer(ctx, run, b, actorB, fixtureID(444), foreign)
	want(r, e, "rejected", "reference_unavailable")
	// Two separate connections compete to claim one SKU for distinct
	// variants in one Store; observe both waiting before releasing lock.
	lock, e := admin.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(context.Background())
	if _, e = lock.Exec(ctx, "SELECT id FROM dsh.store WHERE id=$1 FOR NO KEY UPDATE", a); e != nil {
		t.Fatal(e)
	}
	type response struct {
		r catalogue.Result
		e error
	}
	done := make(chan response, 2)
	offers := []catalogue.OfferIntent{
		{OfferID: fixtureID(435), VariantID: v2, SKU: "RACE", StockMode: "finite", ItemID: item},
		{OfferID: fixtureID(436), VariantID: fixtureID(332), SKU: "RACE", StockMode: "finite", ItemID: item},
	}
	for j, conn := range []*pgx.Conn{run, other} {
		go func(conn *pgx.Conn, j int) {
			r, e := catalogue.CreateOffer(ctx, conn, a, actor, fixtureID(445+j), offers[j])
			done <- response{r, e}
		}(conn, j)
	}
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "catalogue-command-observer")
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
			t.Fatal("catalogue lock waits not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if e = lock.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	wins, losses := 0, 0
	for range 2 {
		select {
		case got := <-done:
			if got.e != nil {
				t.Fatal(got.e)
			}
			switch got.r {
			case catalogue.Result{Outcome: "committed"}:
				wins++
			case catalogue.Result{Outcome: "rejected", Reason: "identity_conflict"}:
				losses++
			default:
				t.Fatal(got.r)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("SKU race %d/%d", wins, losses)
	}
	count("SELECT count(*) FROM dsh.offer WHERE store_id=$1 AND inventory_item_id=$2", 2, a, item)
	count("SELECT count(*) FROM dsh.stock WHERE store_id=$1", 0, a)
	// Existing command result remains private after the local owner changes.
	exec("UPDATE dsh.store SET owner_person_id=$2 WHERE id=$1", a, actorB)
	_, e = catalogue.CreateOffer(ctx, other, a, actor, fixtureID(441), offer)
	if !errors.Is(e, store.ErrAuthority) {
		t.Fatalf("revoked replay %v", e)
	}
	count("SELECT count(*) FROM dsh.catalogue_operation WHERE store_id=$1 AND outcome='committed'", 4, a)
	t.Log("actual catalogue commands, atomic private product/variant creation, scoped offer creation, durable rejection, replay, competing SKU and authority passed")
}
