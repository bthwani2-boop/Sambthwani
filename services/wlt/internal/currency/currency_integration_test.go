//go:build integration

package currency

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgresCurrencyPolicy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	connect := func(env string) *pgx.Conn {
		t.Helper()
		dsn := os.Getenv(env)
		if dsn == "" {
			t.Fatalf("%s must identify the isolated test database", env)
		}
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil || cfg.Database != "sambthwani_currency_test" {
			t.Fatal("refuse non-test database")
		}
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			t.Fatal("test connection failed")
		}
		t.Cleanup(func() { _ = conn.Close(context.Background()) })
		var db string
		if err = conn.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil || db != cfg.Database {
			t.Fatal("database mismatch")
		}
		return conn
	}
	admin, read := connect("WLT_TEST_ADMIN_DSN"), connect("WLT_TEST_DSN")
	var owner, reader string
	var elevated bool
	if err := admin.QueryRow(ctx, "SELECT current_user").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := read.QueryRow(ctx, "SELECT current_user,rolsuper OR rolcreaterole OR rolcreatedb FROM pg_roles WHERE rolname=current_user").Scan(&reader, &elevated); err != nil {
		t.Fatal(err)
	}
	if elevated || owner == reader {
		t.Fatal("reader must be distinct and non-elevated")
	}
	var count int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM wlt.currency").Scan(&count); err != nil || count != 0 {
		t.Fatal("test requires empty migrated database")
	}
	id := "00000000-0000-0000-0000-000000000001"
	actor := "00000000-0000-0000-0000-000000000002"
	ref := Reference{Code: "TST", PolicyID: id, Version: 1}
	wantErr := func(r Reference, want error) {
		t.Helper()
		got, err := Resolve(ctx, read, r)
		if got != (Admission{}) || !errors.Is(err, want) {
			t.Fatalf("got %#v %v want %v", got, err, want)
		}
	}
	want := func(r Reference, scale int16, limit int64, admitted bool) {
		t.Helper()
		got, err := Resolve(ctx, read, r)
		if err != nil || got != (Admission{Reference: r, Scale: scale, MaxMinor: limit, Admitted: admitted}) {
			t.Fatalf("got %#v %v", got, err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	deny := func(conn *pgx.Conn, state, sql string, args ...any) {
		t.Helper()
		_, err := conn.Exec(ctx, sql, args...)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != state {
			t.Fatalf("SQLSTATE %s got %v", state, err)
		}
	}
	wantErr(ref, ErrUnavailable)
	bad := ref
	bad.Version = 0
	wantErr(bad, ErrInput)
	// Synthetic owner fixtures only; no actual currency decision or activation.
	exec("INSERT INTO wlt.currency(id,code,atomic_scale) VALUES($1,'TST',2)", id)
	wantErr(ref, ErrUnavailable)
	const insert = "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by) VALUES($1,$2,$3,$4,$5,$6)"
	deny(admin, "23503", insert, id, 2, 1000, true, "fixture-gap", actor)
	deny(admin, "23514", insert, id, 1, 0, true, "fixture-invalid", actor)
	deny(admin, "23514", "INSERT INTO wlt.currency(id,code,atomic_scale) VALUES('00000000-0000-0000-0000-000000000003','BAD',19)")
	deny(admin, "23505", "INSERT INTO wlt.currency(id,code,atomic_scale) VALUES('00000000-0000-0000-0000-000000000003','TST',2)")
	exec(insert, id, 1, 1000, true, "fixture-1", actor)
	want(ref, 2, 1000, true)
	bad = ref
	bad.Code = "ZZZ"
	wantErr(bad, ErrUnavailable)
	bad = ref
	bad.Version = 2
	wantErr(bad, ErrUnavailable)
	deny(read, "42501", insert, id, 2, 1000, true, "unauthorized", actor)
	deny(read, "42501", "UPDATE wlt.currency SET atomic_scale=0")
	deny(read, "42501", "UPDATE wlt.currency_policy SET max_minor=1")
	deny(read, "42501", "DELETE FROM wlt.currency_policy")
	deny(read, "42501", "DELETE FROM wlt.currency")
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, insert, id, 2, 500, false, "fixture-2", actor); err != nil {
		t.Fatal(err)
	}
	second := ref
	second.Version = 2
	want(ref, 2, 1000, true)
	wantErr(second, ErrUnavailable)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	want(ref, 2, 1000, false)
	want(second, 2, 500, false)
	exec(insert, id, 3, 2000, true, "fixture-3", actor)
	third := ref
	third.Version = 3
	want(ref, 2, 1000, false)
	want(second, 2, 500, false)
	want(third, 2, 2000, true)
	deny(admin, "23505", insert, id, 3, 1000, true, "fixture-conflict", actor)
	deny(admin, "23503", insert, id, 5, 1000, true, "fixture-gap", actor)
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM wlt.currency_policy WHERE currency_id=$1", id).Scan(&count); err != nil || count != 3 {
		t.Fatalf("history count %d %v", count, err)
	}
	if err = read.Close(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(ctx, read, third)
	if err == nil || got != (Admission{}) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("interrupted resolution %#v %v", got, err)
	}
	t.Log("empty migration, version chain, invalid/unknown reference, current and historical applicability, read-only privileges, transaction visibility and interrupted resolution passed")
}
