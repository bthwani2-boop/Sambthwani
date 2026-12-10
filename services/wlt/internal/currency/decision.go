package currency

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	ErrConflict       = errors.New("currency operation identity conflicts")
	ErrAuthority      = errors.New("currency decision authority denied")
	ErrStale          = errors.New("currency policy version is stale")
	ErrReview         = errors.New("approved currency review required")
	ErrOutcomeUnknown = errors.New("currency operation outcome unknown")
)

type Proposal struct {
	ID, CurrencyID            string
	ExpectedVersion, MaxMinor int64
	Admitted                  bool
	DecisionReference         string
}

type Review struct {
	ID, ProposalID string
	Approved       bool
	Evidence       string
}

func evidenceValid(s string) bool {
	return len(s) > 0 && len(s) <= 256 && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
func commit(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
	}
	return nil
}

func lockCurrency(ctx context.Context, tx pgx.Tx, id string) error {
	var got string
	err := tx.QueryRow(ctx, "SELECT id::text FROM wlt.currency WHERE id=$1 FOR NO KEY UPDATE", id).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnavailable
	}
	return err
}
func latest(ctx context.Context, tx pgx.Tx, id string) (int64, error) {
	var version int64
	err := tx.QueryRow(ctx, "SELECT coalesce(max(version),0) FROM wlt.currency_policy WHERE currency_id=$1", id).Scan(&version)
	return version, err
}

// Propose, ReviewProposal and Activate are internal owner operations.
// The caller must verify the distinct current propose/review/activate
// privileges with Identity before invoking them. No such entry point,
// privilege verifier or real currency provisioning is admitted yet.
// These functions do not grant authority to their actor argument.
func Propose(ctx context.Context, conn *pgx.Conn, actor string, p Proposal) error {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(p.ID) || !idPattern.MatchString(p.CurrencyID) ||
		p.ExpectedVersion < 0 || p.ExpectedVersion == math.MaxInt64 || p.MaxMinor <= 0 || !evidenceValid(p.DecisionReference) {
		return ErrInput
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer rollback(tx)
	if err = lockCurrency(ctx, tx, p.CurrencyID); err != nil {
		return err
	}
	var same bool
	check := func() error {
		e := tx.QueryRow(ctx, `SELECT currency_id=$2 AND version=$3 AND max_minor=$4 AND admitted=$5 AND decision_reference=$6 AND proposed_by=$7
		FROM wlt.currency_proposal WHERE id=$1`, p.ID, p.CurrencyID, p.ExpectedVersion+1, p.MaxMinor, p.Admitted, p.DecisionReference, actor).Scan(&same)
		if e == nil && !same {
			return ErrConflict
		}
		return e
	}
	err = check()
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	v, err := latest(ctx, tx, p.CurrencyID)
	if err != nil {
		return err
	}
	if v != p.ExpectedVersion {
		return ErrStale
	}
	tag, err := tx.Exec(ctx, `INSERT INTO wlt.currency_proposal(id,currency_id,version,max_minor,admitted,decision_reference,proposed_by)
	VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, p.ID, p.CurrencyID, p.ExpectedVersion+1, p.MaxMinor, p.Admitted, p.DecisionReference, actor)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return check()
	}
	return commit(ctx, tx)
}

func ReviewProposal(ctx context.Context, conn *pgx.Conn, actor string, r Review) error {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(r.ID) || !idPattern.MatchString(r.ProposalID) || !evidenceValid(r.Evidence) {
		return ErrInput
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer rollback(tx)
	var currency, proposer string
	err = tx.QueryRow(ctx, "SELECT currency_id::text,proposed_by::text FROM wlt.currency_proposal WHERE id=$1", r.ProposalID).Scan(&currency, &proposer)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnavailable
	}
	if err != nil {
		return err
	}
	if proposer == actor {
		return ErrAuthority
	}
	if err = lockCurrency(ctx, tx, currency); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO wlt.currency_review(proposal_id,id,proposed_by,reviewed_by,approved,evidence)
	VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, r.ProposalID, r.ID, proposer, actor, r.Approved, r.Evidence)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		err = tx.QueryRow(ctx, "SELECT id=$2 AND reviewed_by=$3 AND approved=$4 AND evidence=$5 FROM wlt.currency_review WHERE proposal_id=$1", r.ProposalID, r.ID, actor, r.Approved, r.Evidence).Scan(&same)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !same) {
			return ErrConflict
		}
		return err
	}
	return commit(ctx, tx)
}

// Activate uses the immutable proposal identity as the activation identity.
// The proposer cannot activate it. Review is not activation. The original
// activation is replayed only to the same actor after current verification.
func Activate(ctx context.Context, conn *pgx.Conn, actor, proposalID string) (Reference, error) {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(proposalID) {
		return Reference{}, ErrInput
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Reference{}, err
	}
	defer rollback(tx)
	var ref Reference
	var proposer string
	err = tx.QueryRow(ctx, `SELECT c.code,p.currency_id::text,p.version,p.proposed_by::text
	FROM wlt.currency_proposal p JOIN wlt.currency c ON c.id=p.currency_id WHERE p.id=$1`, proposalID).Scan(&ref.Code, &ref.PolicyID, &ref.Version, &proposer)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reference{}, ErrUnavailable
	}
	if err != nil {
		return Reference{}, err
	}
	if actor == proposer {
		return Reference{}, ErrAuthority
	}
	if err = lockCurrency(ctx, tx, ref.PolicyID); err != nil {
		return Reference{}, err
	}
	var original string
	err = tx.QueryRow(ctx, "SELECT recorded_by::text FROM wlt.currency_policy WHERE proposal_id=$1", proposalID).Scan(&original)
	if err == nil {
		if original != actor {
			return Reference{}, ErrConflict
		}
		return ref, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Reference{}, err
	}
	var approved bool
	err = tx.QueryRow(ctx, "SELECT approved FROM wlt.currency_review WHERE proposal_id=$1", proposalID).Scan(&approved)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !approved) {
		return Reference{}, ErrReview
	}
	if err != nil {
		return Reference{}, err
	}
	v, err := latest(ctx, tx, ref.PolicyID)
	if err != nil {
		return Reference{}, err
	}
	if v != ref.Version-1 {
		return Reference{}, ErrStale
	}
	_, err = tx.Exec(ctx, `INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by,proposal_id,proposed_by)
	SELECT currency_id,version,max_minor,admitted,decision_reference,$2,id,proposed_by FROM wlt.currency_proposal WHERE id=$1`, proposalID, actor)
	if err != nil {
		return Reference{}, err
	}
	if err = commit(ctx, tx); err != nil {
		return Reference{}, err
	}
	return ref, nil
}
