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

func TestCurrencyDecisions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	connect := func(env string) *pgx.Conn {
		t.Helper()
		cfg, e := pgx.ParseConfig(os.Getenv(env))
		if e != nil || cfg.Database != "sambthwani_currency_test" {
			t.Fatalf("invalid isolated test environment %s", env)
		}
		conn, e := pgx.ConnectConfig(ctx, cfg)
		if e != nil {
			t.Fatal("test connection failed")
		}
		t.Cleanup(func() { _ = conn.Close(context.Background()) })
		var db string
		if e = conn.QueryRow(ctx, "SELECT current_database()").Scan(&db); e != nil || db != cfg.Database {
			t.Fatal("database mismatch")
		}
		return conn
	}
	admin, read := connect("WLT_TEST_ADMIN_DSN"), connect("WLT_TEST_DSN")
	propose, review, activate, other := connect("WLT_TEST_PROPOSE_DSN"), connect("WLT_TEST_REVIEW_DSN"), connect("WLT_TEST_ACTIVATE_DSN"), connect("WLT_TEST_ACTIVATE_DSN")
	roles := map[string]bool{}
	for _, c := range []*pgx.Conn{read, propose, review, activate} {
		var role string
		var elevated bool
		if e := c.QueryRow(ctx, "SELECT current_user,rolsuper OR rolcreatedb OR rolcreaterole FROM pg_roles WHERE rolname=current_user").Scan(&role, &elevated); e != nil || elevated || roles[role] {
			t.Fatal("distinct non-elevated runtime roles required")
		}
		roles[role] = true
	}
	id := "00000000-0000-0000-0000-000000000001"
	a := "00000000-0000-0000-0000-000000000002"
	b := "00000000-0000-0000-0000-000000000003"
	c := "00000000-0000-0000-0000-000000000004"
	p := Proposal{ID: "00000000-0000-0000-0000-000000000010", CurrencyID: id, ExpectedVersion: 3, MaxMinor: 1500, Admitted: true, DecisionReference: "synthetic-4"}
	r := Review{ID: "00000000-0000-0000-0000-000000000011", ProposalID: p.ID, Approved: true, Evidence: "synthetic-review"}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	deny := func(e, want error) {
		t.Helper()
		if !errors.Is(e, want) {
			t.Fatalf("expected %v, got %v", want, e)
		}
	}
	sqlDeny := func(conn *pgx.Conn, code, sql string, args ...any) {
		t.Helper()
		_, e := conn.Exec(ctx, sql, args...)
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != code {
			t.Fatalf("SQLSTATE %s got %v", code, e)
		}
	}
	count := func(sql string, n int, args ...any) {
		t.Helper()
		var got int
		if e := admin.QueryRow(ctx, sql, args...).Scan(&got); e != nil || got != n {
			t.Fatalf("count %d want %d: %v", got, n, e)
		}
	}
	want := func(v, limit int64, admitted bool) {
		t.Helper()
		ref := Reference{Code: "TST", PolicyID: id, Version: v}
		got, e := Resolve(ctx, read, ref)
		if e != nil || got != (Admission{Reference: ref, Scale: 2, MaxMinor: limit, Admitted: admitted}) {
			t.Fatalf("policy %#v %v", got, e)
		}
	}
	// The previous native test populates the old schema before migration.
	// No approval is fabricated for its historical rows.
	count("SELECT count(*) FROM wlt.currency_policy WHERE currency_id=$1 AND proposal_id IS NULL", 3, id)
	count("SELECT count(*) FROM wlt.currency_proposal", 0)
	want(1, 1000, false)
	want(2, 500, false)
	want(3, 2000, false)
	count("SELECT count(*) FROM wlt.currency_policy WHERE currency_id=$1 AND version=3 AND admitted AND proposal_id IS NULL", 1, id)
	wantErr := func(ref Reference, expected error) {
		t.Helper()
		got, err := Resolve(ctx, read, ref)
		if got != (Admission{}) || !errors.Is(err, expected) {
			t.Fatalf("resolution %#v %v, expected %v", got, err, expected)
		}
	}
	wantErr(Reference{Code: "TST", PolicyID: id, Version: 0}, ErrInput)
	wantErr(Reference{Code: "ZZZ", PolicyID: id, Version: 3}, ErrUnavailable)
	wantErr(Reference{Code: "TST", PolicyID: id, Version: 4}, ErrUnavailable)
	bad := p
	bad.ExpectedVersion = 2
	deny(Propose(ctx, propose, a, bad), ErrStale)
	bad = p
	bad.MaxMinor = 0
	deny(Propose(ctx, propose, a, bad), ErrInput)
	must(Propose(ctx, propose, a, p))
	must(Propose(ctx, propose, a, p))
	bad = p
	bad.MaxMinor = 1400
	deny(Propose(ctx, propose, a, bad), ErrConflict)
	_, e := Activate(ctx, activate, c, p.ID)
	deny(e, ErrReview)
	deny(ReviewProposal(ctx, review, a, r), ErrAuthority)
	must(ReviewProposal(ctx, review, b, r))
	must(ReviewProposal(ctx, review, b, r))
	changed := r
	changed.Approved = false
	deny(ReviewProposal(ctx, review, b, changed), ErrConflict)
	want(3, 2000, false)
	wantErr(Reference{Code: "TST", PolicyID: id, Version: 4}, ErrUnavailable)
	_, e = Activate(ctx, activate, a, p.ID)
	deny(e, ErrAuthority)
	ref, e := Activate(ctx, activate, c, p.ID)
	must(e)
	if ref.Version != 4 {
		t.Fatal(ref)
	}
	got, e := Activate(ctx, other, c, p.ID)
	must(e)
	if got != ref {
		t.Fatal(got)
	}
	_, e = Activate(ctx, activate, b, p.ID)
	deny(e, ErrConflict)
	must(Propose(ctx, propose, a, p))
	want(3, 2000, false)
	want(4, 1500, true)
	count("SELECT count(*) FROM wlt.currency_policy WHERE proposal_id=$1", 1, p.ID)
	// Rejected review is terminal; it cannot be flipped.
	rejected := p
	rejected.ID = "00000000-0000-0000-0000-000000000012"
	rejected.ExpectedVersion = 4
	rejected.Admitted = false
	must(Propose(ctx, propose, a, rejected))
	rr := Review{ID: "00000000-0000-0000-0000-000000000013", ProposalID: rejected.ID, Approved: false, Evidence: "synthetic rejection"}
	must(ReviewProposal(ctx, review, b, rr))
	_, e = Activate(ctx, activate, c, rejected.ID)
	deny(e, ErrReview)
	rr.Approved = true
	deny(ReviewProposal(ctx, review, b, rr), ErrConflict)
	// Role and provenance constraints, even when Go is not the caller.
	sqlDeny(propose, "42501", "INSERT INTO wlt.currency_review(proposal_id,id,proposed_by,reviewed_by,approved,evidence) VALUES($1,$2,$3,$4,true,'bad')", rejected.ID, rr.ID, a, b)
	sqlDeny(review, "42501", "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by) VALUES($1,5,1,true,'bad',$2)", id, c)
	sqlDeny(activate, "23514", "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by) VALUES($1,5,1,true,'bad',$2)", id, c)
	sqlDeny(activate, "23503", "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by,proposal_id,proposed_by) VALUES($1,5,1500,false,'synthetic-4',$2,$3,$4)", id, c, rejected.ID, a)
	sqlDeny(admin, "55000", "UPDATE wlt.currency SET atomic_scale=1 WHERE id=$1", id)
	sqlDeny(admin, "55000", "UPDATE wlt.currency_policy SET max_minor=1 WHERE currency_id=$1 AND version=1", id)
	sqlDeny(admin, "55000", "UPDATE wlt.currency_review SET approved=true WHERE proposal_id=$1", rejected.ID)
	sqlDeny(admin, "55000", "DELETE FROM wlt.currency_proposal WHERE id=$1", rejected.ID)
	// Two different approved proposals compete for one revision.
	ps := []Proposal{p, p}
	ps[0].ID = "00000000-0000-0000-0000-000000000014"
	ps[1].ID = "00000000-0000-0000-0000-000000000015"
	for j := range ps {
		ps[j].ExpectedVersion = 4
		ps[j].Admitted = false
		ps[j].MaxMinor = int64(600 + j)
		must(Propose(ctx, propose, a, ps[j]))
	}
	must(ReviewProposal(ctx, review, b, Review{ID: "00000000-0000-0000-0000-000000000016", ProposalID: ps[0].ID, Approved: true, Evidence: "first"}))
	must(ReviewProposal(ctx, review, b, Review{ID: "00000000-0000-0000-0000-000000000017", ProposalID: ps[1].ID, Approved: true, Evidence: "second"}))
	// An uncommitted approved successor cannot deactivate the current policy
	// for another connection. Roll it back before the real activation race.
	pending, e := activate.Begin(ctx)
	must(e)
	defer pending.Rollback(context.Background())
	_, e = pending.Exec(ctx, "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by,proposal_id,proposed_by) SELECT currency_id,version,max_minor,admitted,decision_reference,$2,id,proposed_by FROM wlt.currency_proposal WHERE id=$1", ps[0].ID, c)
	must(e)
	want(4, 1500, true)
	wantErr(Reference{Code: "TST", PolicyID: id, Version: 5}, ErrUnavailable)
	must(pending.Rollback(ctx))
	observer := connect("WLT_TEST_ADMIN_DSN")
	var pid1, pid2 int32
	must(activate.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid1))
	must(other.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid2))
	lock, e := admin.Begin(ctx)
	must(e)
	defer lock.Rollback(context.Background())
	_, e = lock.Exec(ctx, "SELECT id FROM wlt.currency WHERE id=$1 FOR NO KEY UPDATE", id)
	must(e)
	done := make(chan error, 2)
	for j, conn := range []*pgx.Conn{activate, other} {
		go func(j int, conn *pgx.Conn) { _, e := Activate(ctx, conn, c, ps[j].ID); done <- e }(j, conn)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		must(observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid IN ($1,$2) AND wait_event_type='Lock'", pid1, pid2).Scan(&waiting))
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("activation lock waits not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(lock.Commit(ctx))
	wins, stale := 0, 0
	for range 2 {
		select {
		case e := <-done:
			if e == nil {
				wins++
			} else if errors.Is(e, ErrStale) {
				stale++
			} else {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if wins != 1 || stale != 1 {
		t.Fatalf("activation race %d/%d", wins, stale)
	}
	count("SELECT count(*) FROM wlt.currency_policy WHERE currency_id=$1", 5, id)
	want(4, 1500, false)
	last, e := Resolve(ctx, read, Reference{Code: "TST", PolicyID: id, Version: 5})
	must(e)
	if last.Admitted || (last.MaxMinor != 600 && last.MaxMinor != 601) {
		t.Fatal(last)
	}
	// A pre-provisioned definition with no historical policy starts at one.
	freshID := "00000000-0000-0000-0000-000000000020"
	_, e = admin.Exec(ctx, "INSERT INTO wlt.currency(id,code,atomic_scale) VALUES($1,'TXX',3)", freshID)
	must(e)
	first := Proposal{ID: "00000000-0000-0000-0000-000000000021", CurrencyID: freshID, ExpectedVersion: 0, MaxMinor: 777, Admitted: true, DecisionReference: "synthetic-first"}
	must(Propose(ctx, propose, a, first))
	_, e = Resolve(ctx, read, Reference{Code: "TXX", PolicyID: freshID, Version: 1})
	deny(e, ErrUnavailable)
	must(ReviewProposal(ctx, review, b, Review{ID: "00000000-0000-0000-0000-000000000022", ProposalID: first.ID, Approved: true, Evidence: "first-review"}))
	newRef, e := Activate(ctx, activate, c, first.ID)
	must(e)
	if newRef != (Reference{Code: "TXX", PolicyID: freshID, Version: 1}) {
		t.Fatal(newRef)
	}
	newPolicy, e := Resolve(ctx, read, newRef)
	must(e)
	if newPolicy != (Admission{Reference: newRef, Scale: 3, MaxMinor: 777, Admitted: true}) {
		t.Fatal(newPolicy)
	}
	count("SELECT count(*) FROM wlt.currency_policy WHERE currency_id=$1 AND previous_version IS NULL AND proposal_id=$2", 1, freshID, first.ID)
	must(read.Close(ctx))
	interrupted, e := Resolve(ctx, read, newRef)
	if e == nil || interrupted != (Admission{}) || errors.Is(e, ErrUnavailable) {
		t.Fatalf("interrupted resolution %#v %v", interrupted, e)
	}
	t.Log("legacy history excluded from current admission, proposal/review/activation, replay, self-approval denial, rejected review, provenance and immutability, visibility, concurrent activation and interrupted resolution passed")
}
