-- Draft Store and catalogue identities; no publication or price authority.
BEGIN;

-- Existing inventory fixtures and previously recorded Store identities
-- keep their IDs. Only an explicitly created draft has admission provenance.
ALTER TABLE dsh.store
    ADD COLUMN display_name text,
    ADD COLUMN creation_operation_id uuid,
    ADD COLUMN creation_actor_id uuid,
    ADD COLUMN creation_relation text,
    ADD CONSTRAINT store_draft_creation_check CHECK (
        (display_name IS NULL AND creation_operation_id IS NULL AND creation_actor_id IS NULL AND creation_relation IS NULL)
        OR (display_name IS NOT NULL AND octet_length(display_name) BETWEEN 1 AND 256
            AND display_name = btrim(display_name)
            AND creation_operation_id IS NOT NULL AND creation_actor_id IS NOT NULL
            AND creation_relation IS NOT NULL AND creation_relation IN ('DIRECT','MARKETPLACE'))
    ),
    ADD UNIQUE (creation_actor_id, creation_operation_id);

-- Product scope is either shared or one private Store. Scope keys on
-- dependent rows are constrained references, not independent scope facts.
CREATE TABLE dsh.product (
    id uuid PRIMARY KEY,
    private_store_id uuid REFERENCES dsh.store(id),
    scope_key text GENERATED ALWAYS AS (coalesce(private_store_id::text, 'shared')) STORED,
    display_name text NOT NULL CHECK (octet_length(display_name) BETWEEN 1 AND 256 AND display_name = btrim(display_name)),
    UNIQUE (id, scope_key)
);

CREATE TABLE dsh.variant (
    id uuid PRIMARY KEY,
    product_id uuid NOT NULL,
    scope_key text NOT NULL,
    display_name text NOT NULL CHECK (octet_length(display_name) BETWEEN 1 AND 256 AND display_name = btrim(display_name)),
    UNIQUE (id, scope_key),
    FOREIGN KEY (product_id, scope_key) REFERENCES dsh.product(id, scope_key)
);

-- Draft only: no effective sale price, visibility, checkout or stock copy.
-- Several variants can reference the same physical item. Location selection
-- resolves the existing stock rows under that item in a later owner operation.
CREATE TABLE dsh.offer (
    store_id uuid NOT NULL REFERENCES dsh.store(id),
    id uuid NOT NULL,
    variant_id uuid NOT NULL,
    scope_key text NOT NULL,
    sku text NOT NULL CHECK (octet_length(sku) BETWEEN 1 AND 128 AND sku = btrim(sku)),
    stock_mode text NOT NULL CHECK (stock_mode IN ('finite', 'availability_only')),
    inventory_item_id uuid,
    PRIMARY KEY (store_id, id),
    UNIQUE (store_id, variant_id),
    UNIQUE (store_id, sku),
    CHECK (scope_key = 'shared' OR scope_key = store_id::text),
    CHECK ((stock_mode = 'finite' AND inventory_item_id IS NOT NULL)
        OR (stock_mode = 'availability_only' AND inventory_item_id IS NULL)),
    FOREIGN KEY (variant_id, scope_key) REFERENCES dsh.variant(id, scope_key),
    FOREIGN KEY (store_id, inventory_item_id) REFERENCES dsh.inventory_item(store_id, id)
);

COMMIT;
