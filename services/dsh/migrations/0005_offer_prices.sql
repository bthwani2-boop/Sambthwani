-- Immutable draft offer price revisions linked to the existing catalogue result.
BEGIN;

ALTER TABLE dsh.catalogue_operation
    DROP CONSTRAINT catalogue_operation_kind_check,
    DROP CONSTRAINT catalogue_operation_check,
    ADD CONSTRAINT catalogue_operation_kind_check CHECK (kind IN ('create_private_product', 'add_private_variant', 'create_offer', 'set_draft_price')),
    ADD CONSTRAINT catalogue_operation_result_check CHECK (
        (outcome = 'committed' AND reason IS NULL)
        OR (outcome = 'rejected' AND reason IS NOT NULL AND (
            reason IN ('reference_unavailable', 'identity_conflict')
            OR (kind = 'set_draft_price' AND reason IN ('stale_price', 'incompatible_measure', 'currency_unavailable', 'amount_limit'))
        ))
    ),
    ADD UNIQUE (store_id, id, outcome, kind);

CREATE TABLE dsh.offer_price (
    store_id uuid NOT NULL,
    offer_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    operation_id uuid NOT NULL,
    operation_outcome text GENERATED ALWAYS AS ('committed'::text) STORED,
    operation_kind text GENERATED ALWAYS AS ('set_draft_price'::text) STORED,
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    currency_policy_id uuid NOT NULL,
    currency_policy_version bigint NOT NULL CHECK (currency_policy_version > 0),
    currency_scale smallint NOT NULL CHECK (currency_scale BETWEEN 0 AND 18),
    amount_minor bigint NOT NULL CHECK (amount_minor >= 0),
    item_id uuid NOT NULL,
    canonical_unit text NOT NULL,
    measure_version bigint NOT NULL CHECK (measure_version > 0),
    basis_quanta bigint NOT NULL CHECK (basis_quanta > 0),
    PRIMARY KEY (store_id, offer_id, revision),
    UNIQUE (store_id, operation_id),
    FOREIGN KEY (store_id, offer_id) REFERENCES dsh.offer(store_id, id),
    FOREIGN KEY (store_id, item_id) REFERENCES dsh.inventory_item(store_id, id),
    FOREIGN KEY (store_id, operation_id, operation_outcome, operation_kind)
        REFERENCES dsh.catalogue_operation(store_id, id, outcome, kind)
        DEFERRABLE INITIALLY DEFERRED
);

COMMIT;
