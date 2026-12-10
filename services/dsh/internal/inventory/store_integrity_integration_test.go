//go:build integration

package inventory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Exercise the actual Store owner boundary independently of Go validation.
// Each attempted mutation is rolled back even if the old schema admits it.
func exerciseStoreAdmissionIntegrity(t *testing.T, ctx context.Context, admin, run *pgx.Conn) {
	t.Helper()
	storeID, actor, op := fixtureID(360), fixtureID(361), fixtureID(362)
	const legacy = "INSERT INTO dsh.store(id,owner_person_id,relation) VALUES($1,$2,'DIRECT')"
	const complete = "INSERT INTO dsh.store(id,owner_person_id,relation,display_name,creation_operation_id,creation_actor_id,creation_relation) VALUES($1,$2,'DIRECT','Draft',$3,$4,'DIRECT')"
	tests := []struct {
		name        string
		conn        *pgx.Conn
		code, query string
		args        []any
	}{
		{"runtime_legacy_insert", run, "42501", legacy, []any{storeID, actor}},
		{"runtime_direct_insert", run, "42501", complete, []any{storeID, actor, op, actor}},
		{"inconsistent_initial_actor", admin, "23514", complete, []any{storeID, actor, op, fixtureID(363)}},
		{"creation_name", admin, "55000", "UPDATE dsh.store SET display_name='altered' WHERE id=$1", []any{fixtureID(311)}},
		{"creation_actor", admin, "55000", "UPDATE dsh.store SET creation_actor_id=$2 WHERE id=$1", []any{fixtureID(311), actor}},
		{"creation_operation", admin, "55000", "UPDATE dsh.store SET creation_operation_id=$2 WHERE id=$1", []any{fixtureID(311), op}},
		{"creation_relation", admin, "55000", "UPDATE dsh.store SET creation_relation='DIRECT' WHERE id=$1", []any{fixtureID(311)}},
		{"identity", admin, "55000", "UPDATE dsh.store SET id=$2 WHERE id=$1", []any{fixtureID(311), storeID}},
		{"created_at", admin, "55000", "UPDATE dsh.store SET created_at=created_at+interval '1 second' WHERE id=$1", []any{fixtureID(311)}},
		{"unadmitted_relation_transition", admin, "55000", "UPDATE dsh.store SET relation='DIRECT' WHERE id=$1", []any{fixtureID(311)}},
		{"history_deletion", admin, "55000", "DELETE FROM dsh.store WHERE id=$1", []any{fixtureID(311)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, err := tt.conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			_, err = tx.Exec(ctx, tt.query, tt.args...)
			var pe *pgconn.PgError
			if !errors.As(err, &pe) || pe.Code != tt.code {
				t.Fatalf("wanted SQLSTATE %s, got %v", tt.code, err)
			}
		})
	}

	// The restricted service may execute the native command, but semantic
	// validation and admission must remain identical without Go.
	names := []any{nil, "", " ", "\u00a0draft", "draft\u3000", "a\u0085b", "a\u007fb", "a\nb", strings.Repeat("م", 129)}
	for j, name := range names {
		var result string
		err := run.QueryRow(ctx, "SELECT dsh.create_store_draft($1,$2,$3,$4,'DIRECT')",
			storeID, actor, op, name).Scan(&result)
		if err != nil || result != "invalid" {
			t.Fatalf("native invalid name case %d: %q %v", j, result, err)
		}
	}
	var n int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM dsh.store WHERE id=$1", storeID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("invalid admission left a row: %d %v", n, err)
	}
	// Execute without committing; prove that both identity and provenance
	// roll back together, and that the admitted byte boundary is exact.
	tx, err := run.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	name := strings.Repeat("م", 128)
	var result string
	if err = tx.QueryRow(ctx, "SELECT dsh.create_store_draft($1,$2,$3,$4,'DIRECT')",
		storeID, actor, op, name).Scan(&result); err != nil || result != "created" {
		t.Fatalf("native creation: %q %v", result, err)
	}
	if err = tx.QueryRow(ctx, "SELECT dsh.create_store_draft($1,$2,$3,$4,'DIRECT')",
		storeID, actor, op, name).Scan(&result); err != nil || result != "replayed" {
		t.Fatalf("native replay: %q %v", result, err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM dsh.store WHERE id=$1", storeID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rolled-back admission left a row: %d %v", n, err)
	}
	// Schema visibility does not confer the restricted admission privilege.
	denied, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer denied.Rollback(context.Background())
	for _, stmt := range []string{"CREATE ROLE store_ungranted_probe NOLOGIN", "GRANT USAGE ON SCHEMA dsh TO store_ungranted_probe", "SET LOCAL ROLE store_ungranted_probe"} {
		if _, err = denied.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	_, err = denied.Exec(ctx, "SELECT dsh.create_store_draft($1,$2,$3,'Draft','DIRECT')", storeID, actor, op)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("ungranted role admitted a Store: %v", err)
	}
	if err = denied.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("native Store admission, immutable history, input boundary, rollback and ungranted role denial passed")
}
