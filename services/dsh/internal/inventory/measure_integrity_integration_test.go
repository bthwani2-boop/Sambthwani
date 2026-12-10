//go:build integration

package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The normalized record must remain canonical even if a trusted SQL writer
// bypasses the Go conversion path. The database is the persistence boundary.
func exerciseMeasureIntegrity(t *testing.T, ctx context.Context, run *pgx.Conn) {
	t.Helper()
	s, actor, source := fixtureID(700), fixtureID(701), fixtureID(703)
	must := func(t *testing.T, e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	deny := func(t *testing.T, e error) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != "23514" {
			t.Fatalf("expected measure constraint refusal, got %v", e)
		}
	}
	state := func() [4]int64 {
		t.Helper()
		var v [4]int64
		must(t, run.QueryRow(ctx, "SELECT on_hand,reserved,revision,(SELECT count(*) FROM dsh.inventory_operation WHERE store_id=$1) FROM dsh.stock WHERE store_id=$1 AND id=$2", s, source).Scan(&v[0], &v[1], &v[2], &v[3]))
		return v
	}
	before := state()
	for idx, tc := range []struct {
		name     string
		edit     func(*reservationIntent)
		rejected bool
	}{
		{"offset invalid line increments", func(i *reservationIntent) { i.Demand.Lines[0].Quanta = 1; i.Demand.Lines[1].Quanta = 9 }, false},
		{"wrong line unit", func(i *reservationIntent) { i.Demand.Lines[0].Unit = "g" }, false},
		{"wrong total unit", func(i *reservationIntent) { i.Demand.Totals[0].Unit = "g" }, false},
		{"wrong policy version", func(i *reservationIntent) { i.Policies[0].Version = 2 }, false},
		{"missing policy", func(i *reservationIntent) { i.Policies = []policyReference{} }, false},
		{"duplicate policy", func(i *reservationIntent) { i.Policies = append(i.Policies, i.Policies[0]) }, false},
		{"noncanonical line order", func(i *reservationIntent) {
			i.Demand.Lines[0], i.Demand.Lines[1] = i.Demand.Lines[1], i.Demand.Lines[0]
		}, false},
		{"invalid rejected demand", func(i *reservationIntent) { i.Demand.Lines[0].Quanta = 1; i.Demand.Lines[1].Quanta = 9 }, true},
		{"duplicate rejected line", func(i *reservationIntent) { i.Demand.Lines[1].LineID = i.Demand.Lines[0].LineID }, true},
		{"missing rejected total", func(i *reservationIntent) { i.Demand.Totals = []StockTotal{} }, true},
		{"unknown rejected stock", func(i *reservationIntent) { i.Demand.Lines[0].StockID = fixtureID(999) }, true},
		{"aggregate range", func(i *reservationIntent) { i.Demand.Lines[0].Quanta = 1000; i.Demand.Totals[0].Quanta = 1005 }, true},
		{"extra rejected policy", func(i *reservationIntent) {
			i.Policies = append(i.Policies, policyReference{StockID: fixtureID(704), Version: 1})
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := reservationIntent{Demand: NormalizedDemand{
				Lines:  []StockLine{{LineID: "a", StockID: source, Unit: "mg", Quanta: 5}, {LineID: "b", StockID: source, Unit: "mg", Quanta: 5}},
				Totals: []StockTotal{{StockID: source, Unit: "mg", Quanta: 10}},
			}, Policies: []policyReference{{StockID: source, Version: 1}}}
			tc.edit(&i)
			payload, e := json.Marshal(i)
			must(t, e)
			tx, e := run.Begin(ctx)
			must(t, e)
			defer rollback(tx)
			ref := operationRef{s, fixtureID(950 + idx), actor}
			result := reservationResult{Outcome: "committed"}
			if tc.rejected {
				result = reject("insufficient_stock")
			}
			must(t, recordOutcome(ctx, tx, ref, "reserve", payload, result, nil, nil))
			if !tc.rejected {
				must(t, applyEffect(ctx, tx, s, ref.operationID, "reserve", source, 0, 10))
			}
			deny(t, tx.Commit(ctx))
		})
	}
	for idx, tc := range []struct {
		name, kind, payload string
		hold, line          any
	}{
		{"wrong receipt unit", "receive", `{"Intent":{"StockID":"` + source + `","Units":5,"ExpectedRevision":0,"Evidence":"synthetic receipt"},"Unit":"g","PolicyVersion":1}`, nil, nil},
		{"wrong receipt policy", "receive", `{"Intent":{"StockID":"` + source + `","Units":5,"ExpectedRevision":0,"Evidence":"synthetic receipt"},"Unit":"mg","PolicyVersion":2}`, nil, nil},
		{"wrong hold policy", "release", `{"Intent":{"OperationID":"` + fixtureID(720) + `","LineID":"held","Destination":"","Units":5},"Unit":"mg","PolicyVersion":2}`, fixtureID(720), "held"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, e := run.Begin(ctx)
			must(t, e)
			defer rollback(tx)
			ref := operationRef{s, fixtureID(970 + idx), actor}
			must(t, recordOutcome(ctx, tx, ref, tc.kind, []byte(tc.payload), reservationResult{Outcome: "committed"}, tc.hold, tc.line))
			var onHand, held int64 = 5, 0
			if tc.kind == "release" {
				onHand, held = 0, -5
			}
			must(t, applyEffect(ctx, tx, s, ref.operationID, tc.kind, source, onHand, held))
			deny(t, tx.Commit(ctx))
		})
	}
	if got := state(); got != before {
		t.Fatalf("invalid measure changed durable state: %v -> %v", before, got)
	}
	t.Log("native canonical measure and rejected-intent integrity, atomic rollback passed")
}
