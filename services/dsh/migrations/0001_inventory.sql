-- Initial DSH persistence: canonical Store and physical inventory references.
-- Run as the DSH migration owner, not the application runtime role.
BEGIN;

CREATE SCHEMA dsh;
REVOKE ALL ON SCHEMA dsh FROM PUBLIC;

CREATE TABLE dsh.store (
    id uuid PRIMARY KEY,
    owner_person_id uuid NOT NULL,
    relation text NOT NULL CHECK (relation IN ('DIRECT', 'MARKETPLACE')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- An item is the physical stock identity within one Store, not a Product,
-- Variant, Offer or sales channel. Future offers reference these records.
CREATE TABLE dsh.inventory_item (
    store_id uuid NOT NULL REFERENCES dsh.store(id),
    id uuid NOT NULL,
    canonical_unit text NOT NULL CHECK (canonical_unit <> '' AND canonical_unit = btrim(canonical_unit)),
    increment bigint NOT NULL CHECK (increment > 0),
    quantity_limit bigint NOT NULL CHECK (quantity_limit >= increment),
    policy_version bigint NOT NULL DEFAULT 1 CHECK (policy_version > 0),
    PRIMARY KEY (store_id, id),
    UNIQUE (store_id, id, canonical_unit)
);

CREATE TABLE dsh.inventory_unit (
    store_id uuid NOT NULL,
    item_id uuid NOT NULL,
    canonical_unit text NOT NULL,
    unit text NOT NULL CHECK (unit <> '' AND unit = btrim(unit)),
    numerator bigint NOT NULL CHECK (numerator > 0),
    denominator bigint NOT NULL CHECK (denominator > 0),
    CHECK (unit <> canonical_unit),
    PRIMARY KEY (store_id, item_id, unit),
    FOREIGN KEY (store_id, item_id, canonical_unit)
        REFERENCES dsh.inventory_item(store_id, id, canonical_unit)
);

CREATE TABLE dsh.stock_location (
    store_id uuid NOT NULL REFERENCES dsh.store(id),
    id uuid NOT NULL,
    PRIMARY KEY (store_id, id)
);

CREATE TABLE dsh.stock (
    store_id uuid NOT NULL,
    id uuid NOT NULL,
    item_id uuid NOT NULL,
    location_id uuid NOT NULL,
    on_hand bigint NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    reserved bigint NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    PRIMARY KEY (store_id, id),
    UNIQUE (store_id, item_id, location_id),
    FOREIGN KEY (store_id, item_id) REFERENCES dsh.inventory_item(store_id, id),
    FOREIGN KEY (store_id, location_id) REFERENCES dsh.stock_location(store_id, id)
);

-- Definitive results only. A failed transaction or unknown commit is not
-- represented as a business rejection. The operation and effects commit together.
CREATE TABLE dsh.inventory_operation (
    store_id uuid NOT NULL REFERENCES dsh.store(id),
    id uuid NOT NULL,
    actor_person_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind = 'reserve'),
    intent jsonb NOT NULL CHECK (jsonb_typeof(intent) = 'object'),
    outcome text NOT NULL,
    reason text,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (store_id, id),
    UNIQUE (store_id, id, outcome),
    CHECK ((outcome = 'committed' AND reason IS NULL)
        OR (outcome = 'rejected' AND reason IS NOT NULL AND reason = 'insufficient_stock'))
);

CREATE TABLE dsh.reservation (
    store_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    operation_outcome text GENERATED ALWAYS AS ('committed'::text) STORED,
    line_id text NOT NULL CHECK (line_id <> '' AND octet_length(line_id) <= 128),
    stock_id uuid NOT NULL,
    original_units bigint NOT NULL CHECK (original_units > 0),
    remaining_units bigint NOT NULL CHECK (remaining_units >= 0 AND remaining_units <= original_units),
    PRIMARY KEY (store_id, operation_id, line_id),
    FOREIGN KEY (store_id, operation_id, operation_outcome) REFERENCES dsh.inventory_operation(store_id, id, outcome),
    FOREIGN KEY (store_id, stock_id) REFERENCES dsh.stock(store_id, id)
);

CREATE INDEX reservation_live_stock_idx ON dsh.reservation(store_id, stock_id)
    WHERE remaining_units > 0;

CREATE TABLE dsh.stock_effect (
    store_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    operation_outcome text GENERATED ALWAYS AS ('committed'::text) STORED,
    stock_id uuid NOT NULL,
    on_hand_delta bigint NOT NULL,
    reserved_delta bigint NOT NULL,
    CHECK (on_hand_delta = 0 AND reserved_delta > 0),
    PRIMARY KEY (store_id, operation_id, stock_id),
    FOREIGN KEY (store_id, operation_id, operation_outcome) REFERENCES dsh.inventory_operation(store_id, id, outcome),
    FOREIGN KEY (store_id, stock_id) REFERENCES dsh.stock(store_id, id)
);

COMMIT;
