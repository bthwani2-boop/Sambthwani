//go:build integration

package currency

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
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
	count("SELECT count(*) FROM wlt.currency_proposal WHERE currency_id=$1", 0, id)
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
	// Original admitted records from the populated pre-0003 schema survive
	// independently of new commands and can be read by their original actors.
	upgrade := Proposal{ID: "00000000-0000-0000-0000-000000000031", CurrencyID: "00000000-0000-0000-0000-000000000030", ExpectedVersion: 0, MaxMinor: 888, Admitted: true, DecisionReference: "upgrade-proposal"}
	up, e := ReadProposal(ctx, propose, a, upgrade.ID)
	must(e)
	if up != upgrade {
		t.Fatal(up)
	}
	ur := Review{ID: "00000000-0000-0000-0000-000000000032", ProposalID: upgrade.ID, Approved: true, Evidence: "upgrade-review"}
	upReview, e := ReadReview(ctx, review, b, ur.ID)
	must(e)
	if upReview != ur {
		t.Fatal(upReview)
	}
	upRef, e := ReadActivation(ctx, activate, c, upgrade.ID)
	must(e)
	if upRef != (Reference{Code: "TUP", PolicyID: upgrade.CurrencyID, Version: 1}) {
		t.Fatal(upRef)
	}
	upPolicy, e := Resolve(ctx, read, upRef)
	must(e)
	if upPolicy != (Admission{Reference: upRef, Scale: 2, MaxMinor: 888, Admitted: true}) {
		t.Fatal(upPolicy)
	}

	// Every native command role is execute-only. Even the resolver does not
	// gain access to raw decision or actor metadata.
	for _, conn := range []*pgx.Conn{read, propose, review, activate} {
		for _, table := range []string{"currency", "currency_policy", "currency_proposal", "currency_review"} {
			sqlDeny(conn, "42501", "SELECT count(*) FROM wlt."+table)
		}
	}
	sqlDeny(read, "42501", "SELECT wlt.propose_currency($1,$2,$3,3,1500,true,'denied')", a, p.ID, id)
	sqlDeny(propose, "42501", "SELECT wlt.review_currency($1,$2,$3,true,'denied')", b, r.ID, p.ID)
	sqlDeny(review, "42501", "SELECT wlt.activate_currency($1,$2)", c, p.ID)
	sqlDeny(activate, "42501", "SELECT wlt.propose_currency($1,$2,$3,3,1500,true,'denied')", a, p.ID, id)
	_, e = ReadProposal(ctx, propose, a, p.ID)
	deny(e, ErrUnavailable)
	_, e = ReadReview(ctx, review, b, r.ID)
	deny(e, ErrUnavailable)
	_, e = ReadActivation(ctx, activate, c, p.ID)
	deny(e, ErrUnavailable)

	bad := p
	bad.ExpectedVersion = 2
	deny(Propose(ctx, propose, a, bad), ErrStale)
	bad = p
	bad.MaxMinor = 0
	deny(Propose(ctx, propose, a, bad), ErrInput)
	bad = p
	bad.ExpectedVersion = math.MaxInt64
	deny(Propose(ctx, propose, a, bad), ErrInput)
	for _, invalid := range []string{"", "\u00a0bad", "bad\u00a0", "bad\u0085inside", "bad\u001finside", strings.Repeat("a", 257), "bad\x00", string([]byte{0xff})} {
		bad = p
		bad.DecisionReference = invalid
		deny(Propose(ctx, propose, a, bad), ErrInput)
	}
	// Native input validation also applies to callers that bypass the Go
	// encoding boundary. Null and noncanonical evidence cannot create rows.
	var native string
	must(propose.QueryRow(ctx, "SELECT wlt.propose_currency($1,$2,$3,3,1500,true,NULL)", a, p.ID, id).Scan(&native))
	if native != "invalid" {
		t.Fatal(native)
	}
	count("SELECT count(*) FROM wlt.currency_proposal WHERE id=$1", 0, p.ID)
	observer := connect("WLT_TEST_ADMIN_DSN")
	raceSame := func(conns []*pgx.Conn, run func(*pgx.Conn) error) {
		t.Helper()
		pids := make([]int32, len(conns))
		for i, conn := range conns {
			must(conn.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pids[i]))
		}
		lock, err := admin.Begin(ctx)
		must(err)
		defer lock.Rollback(context.Background())
		_, err = lock.Exec(ctx, "SELECT id FROM wlt.currency WHERE id=$1 FOR NO KEY UPDATE", id)
		must(err)
		done := make(chan error, len(conns))
		for _, conn := range conns {
			go func(conn *pgx.Conn) { done <- run(conn) }(conn)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			var waiting int
			must(observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid=ANY($1) AND wait_event_type='Lock'", pids).Scan(&waiting))
			if waiting == len(conns) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("identical decision lock waits not observed")
			}
			time.Sleep(50 * time.Millisecond)
		}
		must(lock.Commit(ctx))
		for range conns {
			select {
			case err := <-done:
				must(err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	raceSame([]*pgx.Conn{propose, connect("WLT_TEST_PROPOSE_DSN")}, func(conn *pgx.Conn) error { return Propose(ctx, conn, a, p) })
	count("SELECT count(*) FROM wlt.currency_proposal WHERE id=$1", 1, p.ID)
	must(Propose(ctx, propose, a, p))
	original, e := ReadProposal(ctx, propose, a, p.ID)
	must(e)
	if original != p {
		t.Fatal(original)
	}
	hidden, e := ReadProposal(ctx, propose, b, p.ID)
	deny(e, ErrUnavailable)
	if hidden != (Proposal{}) {
		t.Fatal(hidden)
	}
	bad = p
	bad.CurrencyID = "00000000-0000-0000-0000-000000000099"
	deny(Propose(ctx, propose, a, bad), ErrConflict)
	bad = p
	bad.MaxMinor = 1400
	deny(Propose(ctx, propose, a, bad), ErrConflict)
	_, e = Activate(ctx, activate, c, p.ID)
	deny(e, ErrReview)
	deny(ReviewProposal(ctx, review, a, r), ErrAuthority)
	invalidReview := r
	invalidReview.Evidence = "\u3000bad"
	deny(ReviewProposal(ctx, review, b, invalidReview), ErrInput)
	raceSame([]*pgx.Conn{review, connect("WLT_TEST_REVIEW_DSN")}, func(conn *pgx.Conn) error { return ReviewProposal(ctx, conn, b, r) })
	count("SELECT count(*) FROM wlt.currency_review WHERE id=$1", 1, r.ID)
	must(ReviewProposal(ctx, review, b, r))
	originalReview, e := ReadReview(ctx, review, b, r.ID)
	must(e)
	if originalReview != r {
		t.Fatal(originalReview)
	}
	hiddenReview, e := ReadReview(ctx, review, a, r.ID)
	deny(e, ErrUnavailable)
	if hiddenReview != (Review{}) {
		t.Fatal(hiddenReview)
	}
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
	readRef, e := ReadActivation(ctx, activate, c, p.ID)
	must(e)
	if readRef != ref {
		t.Fatal(readRef)
	}
	hiddenRef, e := ReadActivation(ctx, activate, b, p.ID)
	deny(e, ErrUnavailable)
	if hiddenRef != (Reference{}) {
		t.Fatal(hiddenRef)
	}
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
	sqlDeny(activate, "42501", "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by) VALUES($1,5,1,true,'bad',$2)", id, c)
	sqlDeny(propose, "42501", "INSERT INTO wlt.currency_proposal(id,currency_id,version,max_minor,admitted,decision_reference,proposed_by) VALUES($1,$2,5,1,true,'direct',$3)", rejected.ID, id, a)
	sqlDeny(review, "42501", "INSERT INTO wlt.currency_review(proposal_id,id,proposed_by,reviewed_by,approved,evidence) VALUES($1,$2,$3,$4,true,'direct')", rejected.ID, rr.ID, a, b)
	sqlDeny(admin, "23514", "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by) VALUES($1,5,1,true,'bad',$2)", id, c)
	sqlDeny(admin, "23503", "INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by,proposal_id,proposed_by) VALUES($1,5,1500,false,'synthetic-4',$2,$3,$4)", id, c, rejected.ID, a)
	sqlDeny(admin, "55000", "TRUNCATE wlt.currency,wlt.currency_policy,wlt.currency_proposal,wlt.currency_review")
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
	must(pending.QueryRow(ctx, "SELECT wlt.activate_currency($1,$2)", c, ps[0].ID).Scan(&native))
	if native != "committed" {
		t.Fatal(native)
	}
	_, e = ReadActivation(ctx, other, c, ps[0].ID)
	deny(e, ErrUnavailable)
	want(4, 1500, true)
	wantErr(Reference{Code: "TST", PolicyID: id, Version: 5}, ErrUnavailable)
	must(pending.Rollback(ctx))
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
	readRef, e = ReadActivation(ctx, activate, c, p.ID)
	must(e)
	if readRef != ref {
		t.Fatal(readRef)
	}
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
	must(propose.Close(ctx))
	disconnected, e := ReadProposal(ctx, propose, a, p.ID)
	if e == nil || errors.Is(e, ErrUnavailable) || disconnected != (Proposal{}) {
		t.Fatalf("interrupted readback %#v %v", disconnected, e)
	}
	must(read.Close(ctx))
	interrupted, e := Resolve(ctx, read, newRef)
	if e == nil || interrupted != (Admission{}) || errors.Is(e, ErrUnavailable) {
		t.Fatalf("interrupted resolution %#v %v", interrupted, e)
	}
	t.Log("legacy history excluded from current admission, proposal/review/activation, replay, self-approval denial, rejected review, provenance and immutability, visibility, concurrent activation and interrupted resolution passed")
}
