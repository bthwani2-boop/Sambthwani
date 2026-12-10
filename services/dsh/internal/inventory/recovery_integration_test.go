//go:build integration && recovery

package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Run only on an isolated restored database populated by TestPostgresReserve.
func TestRecoveredOutcomes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	run := integrationConnection(t, ctx, "DSH_TEST_DSN", "recovery-reader")
	checkRecordedOutcomes(t, ctx, run)
	var source, dest, held, n int64
	if e := run.QueryRow(ctx, "SELECT on_hand,reserved FROM dsh.stock WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(703)).Scan(&source, &held); e != nil {
		t.Fatal(e)
	}
	if e := run.QueryRow(ctx, "SELECT on_hand FROM dsh.stock WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(704)).Scan(&dest); e != nil {
		t.Fatal(e)
	}
	if source != 550 || held != 200 || dest != 1000 {
		t.Fatalf("restored stock %d/%d/%d", source, held, dest)
	}
	if e := run.QueryRow(ctx, "SELECT count(*) FROM dsh.stock_transfer_arrival WHERE store_id=$1 AND dispatch_id=$2", fixtureID(700), fixtureID(725)).Scan(&n); e != nil || n != 4 {
		t.Fatalf("restored arrivals %d %v", n, e)
	}
	if e := run.QueryRow(ctx, "SELECT amount_minor FROM dsh.offer_price WHERE store_id=$1 AND operation_id=$2", fixtureID(800), fixtureID(808)).Scan(&n); e != nil || n != 300 {
		t.Fatalf("restored price %d %v", n, e)
	}
	_, e := run.Exec(ctx, "UPDATE dsh.inventory_operation SET outcome='rejected' WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(725))
	var pe *pgconn.PgError
	if !errors.As(e, &pe) || pe.Code != "42501" {
		t.Fatalf("restored writer mutated history: %v", e)
	}
	// A definitive rejection must also survive the changed reference state
	// and independent database restore, even if a fresh request is invalid.
	rejected, e := arriveTransfer(ctx, run, operationRef{fixtureID(700), fixtureID(739), fixtureID(701)}, "transfer_receive", transferArrival{DispatchID: fixtureID(725), Units: 251, Evidence: "synthetic arrival"})
	if e != nil || rejected != reject("reference_unavailable") {
		t.Fatalf("restored rejected retry %#v %v", rejected, e)
	}
	// Actual exact retry after independent restore leaves the same receipt.
	r, e := arriveTransfer(ctx, run, operationRef{fixtureID(700), fixtureID(728), fixtureID(701)}, "transfer_receive", transferArrival{DispatchID: fixtureID(725), Units: 250, Evidence: "synthetic arrival"})
	if e != nil || r != (reservationResult{Outcome: "committed"}) {
		t.Fatalf("restored retry %#v %v", r, e)
	}
	if e = run.QueryRow(ctx, "SELECT on_hand FROM dsh.stock WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(704)).Scan(&n); e != nil || n != dest {
		t.Fatalf("restored retry changed quantity %d %v", n, e)
	}
	t.Log("restored original outcomes, current local authority, physical balances, price, restricted history and exact retry passed")
}
