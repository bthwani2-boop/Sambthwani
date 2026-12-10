//go:build integration

package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/catalogue"
	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

// The same readback assertions are used on the original and restored database.
// No command re-execution or fixture write is required for reconciliation.
func checkRecordedOutcomes(t *testing.T, ctx context.Context, c *pgx.Conn) {
	t.Helper()
	s, a := fixtureID(700), fixtureID(701)
	for _, v := range []struct {
		n                     int
		kind, outcome, reason string
	}{
		{725, "transfer_dispatch", "committed", ""},
		{721, "transfer_dispatch", "rejected", "insufficient_stock"},
		{726, "transfer_receive", "rejected", "reference_unavailable"},
		{739, "transfer_receive", "rejected", "reference_unavailable"},
		{728, "transfer_receive", "committed", ""},
		{735, "transfer_return", "committed", ""},
		{736, "transfer_return", "rejected", "transit_quantity"},
	} {
		r, e := readOutcome(ctx, c, operationRef{s, fixtureID(v.n), a})
		if e != nil || r != (operationOutcome{Kind: v.kind, Result: reservationResult{Outcome: v.outcome, Reason: v.reason}}) {
			t.Fatalf("inventory outcome %d: %#v %v", v.n, r, e)
		}
	}
	s, a = fixtureID(800), fixtureID(801)
	for _, v := range []struct {
		n                     int
		kind, outcome, reason string
	}{
		{805, "create_private_product", "committed", ""},
		{806, "create_private_product", "rejected", "identity_conflict"},
		{807, "create_offer", "committed", ""},
		{808, "set_draft_price", "committed", ""},
		{809, "set_draft_price", "rejected", "stale_price"},
	} {
		r, e := catalogue.ReadOutcome(ctx, c, s, a, fixtureID(v.n))
		if e != nil || r != (catalogue.OperationOutcome{Kind: v.kind, Result: catalogue.Result{Outcome: v.outcome, Reason: v.reason}}) {
			t.Fatalf("catalogue outcome %d: %#v %v", v.n, r, e)
		}
	}
	// A missing result never returns a definitive rejection.
	r, e := readOutcome(ctx, c, operationRef{s, fixtureID(725), a})
	if !errors.Is(e, errOutcomeUnavailable) || r != (operationOutcome{}) {
		t.Fatalf("unrelated inventory result %#v %v", r, e)
	}
	cr, e := catalogue.ReadOutcome(ctx, c, fixtureID(700), fixtureID(701), fixtureID(805))
	if !errors.Is(e, catalogue.ErrOutcomeUnavailable) || cr != (catalogue.OperationOutcome{}) {
		t.Fatalf("unrelated catalogue result %#v %v", cr, e)
	}
	// The old owner was revoked during exerciseAdmission. The new owner
	// is not automatically authorized to disclose the old actor's result.
	for _, v := range []struct {
		actor    string
		inv, cat error
	}{
		{fixtureID(602), errAuthority, store.ErrAuthority},
		{fixtureID(603), errOutcomeUnavailable, catalogue.ErrOutcomeUnavailable},
	} {
		r, e := readOutcome(ctx, c, operationRef{fixtureID(600), fixtureID(624), v.actor})
		if !errors.Is(e, v.inv) || r != (operationOutcome{}) {
			t.Fatalf("revoked inventory disclosure %#v %v", r, e)
		}
		cr, e := catalogue.ReadOutcome(ctx, c, fixtureID(600), v.actor, fixtureID(632))
		if !errors.Is(e, v.cat) || cr != (catalogue.OperationOutcome{}) {
			t.Fatalf("revoked catalogue disclosure %#v %v", cr, e)
		}
	}
}

func exerciseOutcomeReadback(t *testing.T, ctx context.Context, admin, run, other *pgx.Conn) {
	t.Helper()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	s, a, p, v, item, offer := fixtureID(800), fixtureID(801), fixtureID(802), fixtureID(803), fixtureID(810), fixtureID(811)
	_, e := store.CreateDraft(ctx, run, a, store.DraftIntent{StoreID: s, OperationID: fixtureID(804), Name: "Outcome test", Relation: "DIRECT"})
	must(e)
	// Use actual owner commands. Ignore the acknowledgement and resolve by ID
	// on a fresh connection, without reissuing the creation or price mutation.
	i := catalogue.ProductIntent{ProductID: p, Name: "Outcome item", VariantID: v, VariantName: "Default"}
	r, e := catalogue.CreatePrivateProduct(ctx, run, s, a, fixtureID(805), i)
	must(e)
	if r.Outcome != "committed" {
		t.Fatal(r)
	}
	r, e = catalogue.CreatePrivateProduct(ctx, run, s, a, fixtureID(806), i)
	must(e)
	if r.Outcome != "rejected" {
		t.Fatal(r)
	}
	ir, e := createItem(ctx, run, operationRef{s, fixtureID(812), a}, itemIntent{ItemID: item, CanonicalUnit: "mg", Increment: 1, Limit: 1000})
	must(e)
	if ir.Outcome != "committed" {
		t.Fatal(ir)
	}
	r, e = catalogue.CreateOffer(ctx, run, s, a, fixtureID(807), catalogue.OfferIntent{OfferID: offer, VariantID: v, SKU: "OUTCOME", StockMode: "finite", ItemID: item})
	must(e)
	if r.Outcome != "committed" {
		t.Fatal(r)
	}
	policy := catalogue.CurrencyAdmission{Code: "TST", PolicyID: fixtureID(813), Version: 1, Scale: 2, MaxMinor: 10000, Admitted: true}
	price := catalogue.PriceIntent{OfferID: offer, Currency: policy.Code, CurrencyPolicyID: policy.PolicyID, CurrencyPolicyVersion: 1, AmountMinor: 300, CanonicalUnit: "mg", MeasureVersion: 1, BasisQuanta: 1000}
	r, e = catalogue.SetDraftPrice(ctx, run, s, a, fixtureID(808), price, &policy)
	must(e)
	if r.Outcome != "committed" {
		t.Fatal(r)
	}
	r, e = catalogue.SetDraftPrice(ctx, run, s, a, fixtureID(809), price, &policy)
	must(e)
	if r.Outcome != "rejected" {
		t.Fatal(r)
	}
	reader := integrationConnection(t, ctx, "DSH_TEST_DSN", "outcome-fresh")
	checkRecordedOutcomes(t, ctx, reader)
	// A pending result under a real native transaction is not visible or
	// definitive. Use a real empty stock identity and a canonical rejected intent.
	location, stock := fixtureID(815), fixtureID(816)
	fixtureAdmission(t, ctx, run, operationRef{s, fixtureID(817), a}, locationIntent{location})
	fixtureAdmission(t, ctx, run, operationRef{s, fixtureID(818), a}, openStockIntent{StockID: stock, ItemID: item, LocationID: location})
	payload, e := json.Marshal(reservationIntent{Demand: NormalizedDemand{
		Lines:  []StockLine{{LineID: "pending", StockID: stock, Unit: "mg", Quanta: 1}},
		Totals: []StockTotal{{StockID: stock, Unit: "mg", Quanta: 1}},
	}, Policies: []policyReference{{StockID: stock, Version: 1}}})
	must(e)
	pending := fixtureID(814)
	ref := operationRef{s, pending, a}
	tx, prior, e := beginOperation(ctx, run, ref, "reserve", false)
	must(e)
	defer rollback(tx)
	if prior != nil {
		t.Fatal("pending fixture already recorded")
	}
	must(recordOutcome(ctx, tx, ref, "reserve", payload, reject("insufficient_stock"), nil, nil))
	out, e := readOutcome(ctx, other, operationRef{s, pending, a})
	if !errors.Is(e, errOutcomeUnavailable) || out != (operationOutcome{}) {
		t.Fatalf("uncommitted outcome %#v %v", out, e)
	}
	must(tx.Commit(ctx))
	out, e = readOutcome(ctx, reader, operationRef{s, pending, a})
	if e != nil || out != (operationOutcome{Kind: "reserve", Result: reject("insufficient_stock")}) {
		t.Fatalf("committed outcome %#v %v", out, e)
	}
	// Readback does not create new effects, change prices or alter quantities.
	var n int
	must(admin.QueryRow(ctx, "SELECT count(*) FROM dsh.catalogue_operation WHERE store_id=$1", s).Scan(&n))
	if n != 5 {
		t.Fatal(n)
	}
	must(admin.QueryRow(ctx, "SELECT count(*) FROM dsh.offer_price WHERE store_id=$1", s).Scan(&n))
	if n != 1 {
		t.Fatal(n)
	}
	must(admin.QueryRow(ctx, "SELECT count(*) FROM dsh.stock_effect WHERE store_id=$1", s).Scan(&n))
	if n != 0 {
		t.Fatal(n)
	}
	must(reader.Close(ctx))
	out, e = readOutcome(ctx, reader, operationRef{s, pending, a})
	if e == nil || errors.Is(e, errOutcomeUnavailable) || out != (operationOutcome{}) {
		t.Fatalf("failed connection %#v %v", out, e)
	}
	cr, e := catalogue.ReadOutcome(ctx, reader, s, a, fixtureID(808))
	if e == nil || errors.Is(e, catalogue.ErrOutcomeUnavailable) || cr != (catalogue.OperationOutcome{}) {
		t.Fatalf("failed catalogue connection %#v %v", cr, e)
	}
	t.Log("owner-authorized inventory and catalogue outcome readback, original actor isolation, pending visibility, no duplicate effect and failed connection passed")
}
