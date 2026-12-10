-- WLT currency definitions and append-only policy history.
-- No currency is admitted by this migration. Only a separately authorized
-- provisioning owner may create definitions or policy revisions.
BEGIN;

CREATE SCHEMA wlt;
REVOKE ALL ON SCHEMA wlt FROM PUBLIC;

CREATE TABLE wlt.currency (
    id uuid PRIMARY KEY,
    code text NOT NULL UNIQUE CHECK (code ~ '^[A-Z]{3}$'),
    atomic_scale smallint NOT NULL CHECK (atomic_scale BETWEEN 0 AND 18)
);

CREATE TABLE wlt.currency_policy (
    currency_id uuid NOT NULL REFERENCES wlt.currency(id),
    version bigint NOT NULL CHECK (version > 0),
    previous_version bigint GENERATED ALWAYS AS (
        CASE WHEN version > 1 THEN version - 1 ELSE NULL END
    ) STORED,
    max_minor bigint NOT NULL CHECK (max_minor > 0),
    admitted boolean NOT NULL,
    decision_reference text NOT NULL CHECK (octet_length(decision_reference) BETWEEN 1 AND 256 AND decision_reference = btrim(decision_reference)),
    recorded_by uuid NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (currency_id, version),
    FOREIGN KEY (currency_id, previous_version) REFERENCES wlt.currency_policy(currency_id, version)
);

COMMIT;
