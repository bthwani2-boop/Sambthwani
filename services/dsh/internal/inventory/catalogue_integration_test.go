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

func exerciseCatalogue(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	actor, otherActor := fixtureID(300), fixtureID(301)
	a, b, c := fixtureID(310), fixtureID(311), fixtureID(312)
	intent := store.DraftIntent{StoreID: a, OperationID: fixtureID(320), Name: "متجر أول", Relation: "DIRECT"}
	create := func(conn *pgx.Conn, person string, i store.DraftIntent) {
		t.Helper()
		got, e := store.CreateDraft(ctx, conn, person, i)
		if e != nil || got != i.StoreID {
			t.Fatalf("create draft %q %v", got, e)
		}
	}
	deny := func(person string, i store.DraftIntent, want error) {
		t.Helper()
		got, e := store.CreateDraft(ctx, run, person, i)
		if got != "" || !errors.Is(e, want) {
			t.Fatalf("expected draft denial %v: %q %v", want, got, e)
		}
	}
	create(run, actor, intent)
	create(other, actor, intent)
	changed := intent
	changed.Name = "different"
	deny(actor, changed, store.ErrConflict)
	changed = intent
	changed.StoreID = b
	deny(actor, changed, store.ErrConflict)
	changed = intent
	changed.OperationID = fixtureID(321)
	deny(otherActor, changed, store.ErrConflict)
	changed = intent
	changed.Name = " "
	deny(actor, changed, store.ErrInput)
	changed = intent
	changed.Relation = "ACTIVE"
	deny(actor, changed, store.ErrInput)
	changed = intent
	changed.Name = "bad\x00name"
	deny(actor, changed, store.ErrInput)
	// A real competing insert on the original actor/operation unique key.
	second := store.DraftIntent{StoreID: b, OperationID: fixtureID(322), Name: "Second", Relation: "MARKETPLACE"}
	lock, e := admin.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(context.Background())
	if _, e = lock.Exec(ctx, "INSERT INTO dsh.store(id,owner_person_id,relation,display_name,creation_operation_id,creation_actor_id,creation_relation) VALUES($1,$2,$3,$4,$5,$2,$3)", b, actor, second.Relation, second.Name, second.OperationID); e != nil {
		t.Fatal(e)
	}
	type response struct {
		id  string
		err error
	}
	done := make(chan response, 2)
	for _, conn := range []*pgx.Conn{run, other} {
		go func(conn *pgx.Conn) { v, e := store.CreateDraft(ctx, conn, actor, second); done <- response{v, e} }(conn)
	}
	observer := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "catalogue-observer")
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
			t.Fatal("concurrent draft insert wait not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if e = lock.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		select {
		case r := <-done:
			if r.err != nil || r.id != b {
				t.Fatalf("draft replay %q %v", r.id, r.err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	create(run, otherActor, store.DraftIntent{StoreID: c, OperationID: fixtureID(320), Name: "Other Merchant", Relation: "DIRECT"})
	var count int
	if e = admin.QueryRow(ctx, "SELECT count(*) FROM dsh.store WHERE owner_person_id=$1", actor).Scan(&count); e != nil || count != 2 {
		t.Fatalf("merchant stores %d %v", count, e)
	}
	if e = admin.QueryRow(ctx, "SELECT count(*) FROM dsh.stock WHERE store_id IN ($1,$2,$3)", a, b, c).Scan(&count); e != nil || count != 0 {
		t.Fatalf("invented opening stock %d %v", count, e)
	}
	tx, e := store.BeginOwner(ctx, run, c, actor)
	if tx != nil {
		_ = tx.Rollback(ctx)
	}
	if !errors.Is(e, store.ErrAuthority) {
		t.Fatalf("cross Store authority %v", e)
	}
	exec := func(conn *pgx.Conn, sql string, args ...any) {
		t.Helper()
		if _, e := conn.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	reject := func(conn *pgx.Conn, code, sql string, args ...any) {
		t.Helper()
		_, e := conn.Exec(ctx, sql, args...)
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != code {
			t.Fatalf("wanted SQLSTATE %s, got %v", code, e)
		}
	}
	// Catalogue writer/admission not implemented. These are explicit
	// migration-owner fixtures to prove the relational contracts only.
	shared, private, sv, pv, sv2, item := fixtureID(330), fixtureID(331), fixtureID(332), fixtureID(333), fixtureID(334), fixtureID(335)
	exec(admin, "INSERT INTO dsh.product(id,display_name) VALUES($1,'Shared')", shared)
	exec(admin, "INSERT INTO dsh.product(id,private_store_id,display_name) VALUES($1,$2,'Private')", private, a)
	exec(admin, "INSERT INTO dsh.variant(id,product_id,scope_key,display_name) VALUES($1,$2,'shared','Regular'),($3,$2,'shared','Large'),($4,$5,$6,'Private variant')", sv, shared, sv2, pv, private, a)
	for _, s := range []struct{ id, owner string }{{a, actor}, {c, otherActor}} {
		fixtureAdmission(t, ctx, run, operationRef{s.id, fixtureID(10000), s.owner}, itemIntent{ItemID: item, CanonicalUnit: "mg", Increment: 1, Limit: 1000})
	}
	const offerSQL = "INSERT INTO dsh.offer(store_id,id,variant_id,scope_key,sku,stock_mode,inventory_item_id) VALUES($1,$2,$3,$4,$5,$6,$7)"
	exec(admin, offerSQL, a, fixtureID(340), sv, "shared", "SAME-SKU", "finite", item)
	exec(admin, offerSQL, c, fixtureID(341), sv, "shared", "SAME-SKU", "finite", item)
	exec(admin, offerSQL, a, fixtureID(342), sv2, "shared", "SECOND", "finite", item)
	exec(admin, offerSQL, a, fixtureID(343), pv, a, "PRIVATE", "availability_only", nil)
	reject(admin, "23514", offerSQL, c, fixtureID(344), pv, a, "OTHER-PRIVATE", "availability_only", nil)
	reject(admin, "23503", offerSQL, b, fixtureID(345), pv, "shared", "FORGED-SCOPE", "availability_only", nil)
	reject(admin, "23503", offerSQL, b, fixtureID(346), sv, "shared", "FOREIGN-STOCK", "finite", item)
	reject(admin, "23514", offerSQL, b, fixtureID(347), sv, "shared", "MISSING-STOCK", "finite", nil)
	reject(admin, "23514", offerSQL, b, fixtureID(348), sv, "shared", "EXTRA-STOCK", "availability_only", item)
	reject(admin, "23505", offerSQL, a, fixtureID(349), sv, "shared", "DUP-VARIANT", "finite", item)
	reject(admin, "23505", offerSQL, c, fixtureID(350), sv2, "shared", "SAME-SKU", "finite", item)
	reject(admin, "23503", "INSERT INTO dsh.variant(id,product_id,scope_key,display_name) VALUES($1,$2,'shared','Bad')", fixtureID(351), private)
	reject(run, "42501", "UPDATE dsh.product SET display_name='unauthorized'")
	reject(run, "42501", "DELETE FROM dsh.store WHERE id=$1", a)
	if e = admin.QueryRow(ctx, "SELECT count(*) FROM dsh.offer WHERE store_id=$1 AND inventory_item_id=$2", a, item).Scan(&count); e != nil || count != 2 {
		t.Fatalf("shared stock reference count %d %v", count, e)
	}
	exec(admin, "UPDATE dsh.store SET owner_person_id=$2 WHERE id=$1", a, otherActor)
	deny(actor, intent, store.ErrAuthority)
	exerciseStoreAdmissionIntegrity(t, ctx, admin, run)
	t.Log("Store draft creation, lock-observed concurrent replay, actor ownership, shared/private catalogue scope, Store SKU uniqueness and same-item offers passed")
}
