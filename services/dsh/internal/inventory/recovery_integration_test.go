//go:build integration && recovery

package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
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
	// A new write after restore must use the same projection and grants,
	// rather than relying only on replay of a historical operation.
	var rev int64
	if e = run.QueryRow(ctx, "SELECT revision FROM dsh.stock WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(703)).Scan(&rev); e != nil {
		t.Fatal(e)
	}
	receipt := adjustmentRequest{storeID: fixtureID(700), actorID: fixtureID(701), operationID: fixtureID(799), kind: "receive", intent: adjustmentIntent{StockID: fixtureID(703), Units: 5, Evidence: "synthetic post-restore receipt"}}
	for range 2 {
		r, e = adjustStock(ctx, run, receipt)
		if e != nil || r != (reservationResult{Outcome: "committed"}) {
			t.Fatalf("restored new receipt/replay %#v %v", r, e)
		}
	}
	var newRev int64
	if e = run.QueryRow(ctx, "SELECT on_hand,revision FROM dsh.stock WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(703)).Scan(&n, &newRev); e != nil || n != source+5 || newRev != rev+1 {
		t.Fatalf("restored projection %d revision %d %v", n, newRev, e)
	}
	_, e = run.Exec(ctx, "UPDATE dsh.stock SET on_hand=0 WHERE store_id=$1 AND id=$2", fixtureID(700), fixtureID(703))
	if !errors.As(e, &pe) || pe.Code != "42501" {
		t.Fatalf("restored writer bypassed projection: %v", e)
	}
	for range 2 {
		fixtureAdmission(t, ctx, run, operationRef{fixtureID(700), fixtureID(900), fixtureID(701)}, itemIntent{ItemID: fixtureID(901), CanonicalUnit: "mg", Increment: 5, Limit: 1000, Units: map[string]Scale{"g": {1000, 1}}})
		fixtureAdmission(t, ctx, run, operationRef{fixtureID(700), fixtureID(902), fixtureID(701)}, locationIntent{fixtureID(903)})
		fixtureAdmission(t, ctx, run, operationRef{fixtureID(700), fixtureID(904), fixtureID(701)}, openStockIntent{fixtureID(905), fixtureID(901), fixtureID(903)})
	}
	if e = run.QueryRow(ctx, "SELECT count(*) FROM dsh.stock WHERE store_id=$1 AND id=$2 AND on_hand=0 AND reserved=0 AND revision=1", fixtureID(700), fixtureID(905)).Scan(&n); e != nil || n != 1 {
		t.Fatalf("restored admission projection %d %v", n, e)
	}
	if e = run.QueryRow(ctx, "SELECT count(*) FROM dsh.inventory_unit WHERE store_id=$1 AND item_id=$2 AND unit='g' AND numerator=1000 AND denominator=1", fixtureID(700), fixtureID(901)).Scan(&n); e != nil || n != 1 {
		t.Fatalf("restored measure projection %d %v", n, e)
	}
	exerciseMeasureIntegrity(t, ctx, run)
	admin := integrationConnection(t, ctx, "DSH_TEST_ADMIN_DSN", "recovery-store-admin")
	exerciseStoreAdmissionIntegrity(t, ctx, admin, run)
	// Retained creation replay and a new admitted draft both work with the
	// restored native grants, without granting a second writer.
	oldDraft := store.DraftIntent{StoreID: fixtureID(312), OperationID: fixtureID(320), Name: "Other Merchant", Relation: "DIRECT"}
	newDraft := store.DraftIntent{StoreID: fixtureID(364), OperationID: fixtureID(365), Name: "Recovered draft", Relation: "MARKETPLACE"}
	for _, i := range []store.DraftIntent{oldDraft, newDraft, newDraft} {
		if id, err := store.CreateDraft(ctx, run, fixtureID(301), i); err != nil || id != i.StoreID {
			t.Fatalf("restored Store draft %q %v", id, err)
		}
	}

	t.Log("restored outcomes, balances, price, restricted history, exact retry, new movement and identity admission passed")
}
