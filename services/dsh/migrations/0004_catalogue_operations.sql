-- Owner-local catalogue command outcomes. No sale or publication activation.
BEGIN;

CREATE TABLE dsh.catalogue_operation (
    store_id uuid NOT NULL REFERENCES dsh.store(id),
    id uuid NOT NULL,
    actor_person_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('create_private_product', 'add_private_variant', 'create_offer')),
    intent jsonb NOT NULL CHECK (jsonb_typeof(intent) = 'object'),
    outcome text NOT NULL,
    reason text,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (store_id, id),
    CHECK ((outcome = 'committed' AND reason IS NULL)
        OR (outcome = 'rejected' AND reason IS NOT NULL AND reason IN ('reference_unavailable', 'identity_conflict')))
);

COMMIT;
