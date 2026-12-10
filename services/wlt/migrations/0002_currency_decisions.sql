-- Add attributable, append-only proposal/review and activation provenance.
BEGIN;

CREATE TABLE wlt.currency_proposal (
    id uuid PRIMARY KEY,
    currency_id uuid NOT NULL REFERENCES wlt.currency(id),
    version bigint NOT NULL CHECK (version > 0),
    max_minor bigint NOT NULL CHECK (max_minor > 0),
    admitted boolean NOT NULL,
    decision_reference text NOT NULL CHECK (octet_length(decision_reference) BETWEEN 1 AND 256 AND decision_reference = btrim(decision_reference)),
    proposed_by uuid NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, proposed_by),
    UNIQUE (id, currency_id, version, max_minor, admitted, decision_reference, proposed_by)
);

CREATE TABLE wlt.currency_review (
    proposal_id uuid PRIMARY KEY,
    id uuid NOT NULL UNIQUE,
    proposed_by uuid NOT NULL,
    reviewed_by uuid NOT NULL,
    approved boolean NOT NULL,
    evidence text NOT NULL CHECK (octet_length(evidence) BETWEEN 1 AND 256 AND evidence = btrim(evidence)),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (reviewed_by <> proposed_by),
    FOREIGN KEY (proposal_id, proposed_by) REFERENCES wlt.currency_proposal(id, proposed_by),
    UNIQUE (proposal_id, approved)
);

ALTER TABLE wlt.currency_policy
    ADD COLUMN proposal_id uuid,
    ADD COLUMN proposed_by uuid,
    ADD COLUMN review_approved boolean GENERATED ALWAYS AS (true) STORED,
    ADD UNIQUE (proposal_id),
    ADD FOREIGN KEY (proposal_id, currency_id, version, max_minor, admitted, decision_reference, proposed_by)
        REFERENCES wlt.currency_proposal(id, currency_id, version, max_minor, admitted, decision_reference, proposed_by),
    ADD FOREIGN KEY (proposal_id, review_approved) REFERENCES wlt.currency_review(proposal_id, approved),
    ADD CONSTRAINT policy_activation_provenance CHECK (
        proposal_id IS NOT NULL AND proposed_by IS NOT NULL AND recorded_by <> proposed_by
    ) NOT VALID;

-- The NOT VALID constraint deliberately preserves pre-migration rows without
-- inventing approvals. It applies to every new row. No mutable status mirror.
CREATE FUNCTION wlt.reject_currency_history_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'currency history is append-only' USING ERRCODE = '55000';
END;
$$;

CREATE TRIGGER currency_immutable BEFORE UPDATE OR DELETE ON wlt.currency
    FOR EACH ROW EXECUTE FUNCTION wlt.reject_currency_history_change();
CREATE TRIGGER currency_policy_immutable BEFORE UPDATE OR DELETE ON wlt.currency_policy
    FOR EACH ROW EXECUTE FUNCTION wlt.reject_currency_history_change();
CREATE TRIGGER currency_proposal_immutable BEFORE UPDATE OR DELETE ON wlt.currency_proposal
    FOR EACH ROW EXECUTE FUNCTION wlt.reject_currency_history_change();
CREATE TRIGGER currency_review_immutable BEFORE UPDATE OR DELETE ON wlt.currency_review
    FOR EACH ROW EXECUTE FUNCTION wlt.reject_currency_history_change();

COMMIT;
