//go:build integration && recovery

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

// Run only after the isolated database is restored from TestCurrencyDecisions.
func TestRecoveredCurrencyDecisions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	connect := func(env string) *pgx.Conn {
		t.Helper()
		cfg, err := pgx.ParseConfig(os.Getenv(env))
		if err != nil || cfg.Database != "sambthwani_currency_test" {
			t.Fatal("refuse non-test database")
		}
		c, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			t.Fatal("restored connection failed")
		}
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		var db string
		if err = c.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil || db != cfg.Database {
			t.Fatal("database identity mismatch")
		}
		return c
	}
	admin, reader, activator := connect("WLT_TEST_ADMIN_DSN"), connect("WLT_TEST_DSN"), connect("WLT_TEST_ACTIVATE_DSN")
	proposer, reviewer := connect("WLT_TEST_PROPOSE_DSN"), connect("WLT_TEST_REVIEW_DSN")
	const oldID = "00000000-0000-0000-0000-000000000001"
	const newID = "00000000-0000-0000-0000-000000000020"
	for _, want := range []Admission{
		{Reference: Reference{Code: "TST", PolicyID: oldID, Version: 3}, Scale: 2, MaxMinor: 2000},
		{Reference: Reference{Code: "TST", PolicyID: oldID, Version: 4}, Scale: 2, MaxMinor: 1500},
		{Reference: Reference{Code: "TXX", PolicyID: newID, Version: 1}, Scale: 3, MaxMinor: 777, Admitted: true},
	} {
		got, err := Resolve(ctx, reader, want.Reference)
		if err != nil || got != want {
			t.Fatalf("restored policy %#v %v, expected %#v", got, err, want)
		}
	}
	ref, err := Activate(ctx, activator, "00000000-0000-0000-0000-000000000004", "00000000-0000-0000-0000-000000000021")
	if err != nil || ref != (Reference{Code: "TXX", PolicyID: newID, Version: 1}) {
		t.Fatalf("restored activation replay %#v %v", ref, err)
	}
	recoveredProposal, err := ReadProposal(ctx, proposer, "00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000021")
	if err != nil || recoveredProposal != (Proposal{ID: "00000000-0000-0000-0000-000000000021", CurrencyID: newID, ExpectedVersion: 0, MaxMinor: 777, Admitted: true, DecisionReference: "synthetic-first"}) {
		t.Fatalf("restored proposal %#v %v", recoveredProposal, err)
	}
	recoveredReview, err := ReadReview(ctx, reviewer, "00000000-0000-0000-0000-000000000003", "00000000-0000-0000-0000-000000000022")
	if err != nil || recoveredReview != (Review{ID: "00000000-0000-0000-0000-000000000022", ProposalID: recoveredProposal.ID, Approved: true, Evidence: "first-review"}) {
		t.Fatalf("restored review %#v %v", recoveredReview, err)
	}
	readRef, err := ReadActivation(ctx, activator, "00000000-0000-0000-0000-000000000004", recoveredProposal.ID)
	if err != nil || readRef != ref {
		t.Fatalf("restored readback %#v %v", readRef, err)
	}
	hidden, err := ReadActivation(ctx, activator, "00000000-0000-0000-0000-000000000003", recoveredProposal.ID)
	if !errors.Is(err, ErrUnavailable) || hidden != (Reference{}) {
		t.Fatalf("restored unauthorized readback %#v %v", hidden, err)
	}
	var count int
	if err = admin.QueryRow(ctx, "SELECT count(*) FROM wlt.currency_policy WHERE currency_id=$1", newID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("restored replay changed history %d %v", count, err)
	}
	_, err = Activate(ctx, activator, "00000000-0000-0000-0000-000000000004", "00000000-0000-0000-0000-000000000012")
	if !errors.Is(err, ErrReview) {
		t.Fatalf("restored rejection %v", err)
	}
	_, err = reader.Exec(ctx, "UPDATE wlt.currency_policy SET max_minor=1")
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("restored reader write denial %v", err)
	}
	_, err = admin.Exec(ctx, "UPDATE wlt.currency_policy SET max_minor=1")
	if !errors.As(err, &pe) || pe.Code != "55000" {
		t.Fatalf("restored history mutation denial %v", err)
	}
	t.Log("restored historical/current applicability, exact activation replay, rejection and immutable history passed")
}
