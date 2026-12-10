-- In-transit goods are derived from the same immutable stock effects.
BEGIN;

ALTER TABLE dsh.inventory_operation
    DROP CONSTRAINT inventory_operation_kind_check,
    DROP CONSTRAINT inventory_operation_hold_reference_check,
    DROP CONSTRAINT inventory_operation_result_check,
    ADD CONSTRAINT inventory_operation_kind_check CHECK (kind IN (
        'reserve', 'receive', 'correct', 'release', 'consume', 'move',
        'create_item', 'create_location', 'open_stock',
        'transfer_dispatch', 'transfer_receive', 'transfer_return'
    )),
    ADD CONSTRAINT inventory_operation_hold_reference_check CHECK (
        (kind IN ('release', 'consume', 'move') AND reservation_operation_id IS NOT NULL AND reservation_line_id IS NOT NULL)
        OR (kind NOT IN ('release', 'consume', 'move')
            AND reservation_operation_id IS NULL AND reservation_line_id IS NULL)
    ),
    ADD CONSTRAINT inventory_operation_result_check CHECK (
        (outcome = 'committed' AND reason IS NULL)
        OR (outcome = 'rejected' AND reason IS NOT NULL AND (
            (kind = 'reserve' AND reason = 'insufficient_stock')
            OR (kind = 'receive' AND reason = 'quantity_limit')
            OR (kind = 'correct' AND reason IN ('stale_stock', 'no_change'))
            OR (kind = 'release' AND reason = 'hold_quantity')
            OR (kind = 'consume' AND reason IN ('hold_quantity', 'insufficient_stock'))
            OR (kind = 'move' AND reason IN ('hold_quantity', 'destination_ineligible', 'insufficient_stock'))
            OR (kind IN ('create_item', 'create_location') AND reason = 'identity_conflict')
            OR (kind = 'open_stock' AND reason IN ('identity_conflict', 'reference_unavailable'))
            OR (kind = 'transfer_dispatch' AND reason IN ('destination_ineligible', 'insufficient_stock', 'stale_stock'))
            OR (kind IN ('transfer_receive', 'transfer_return') AND reason IN ('reference_unavailable', 'transit_quantity', 'quantity_limit'))
        ))
    );

ALTER TABLE dsh.stock_effect
    DROP CONSTRAINT stock_effect_kind_check,
    ADD CONSTRAINT stock_effect_kind_check CHECK (
        (operation_kind = 'reserve' AND on_hand_delta = 0 AND reserved_delta > 0)
        OR (operation_kind = 'receive' AND on_hand_delta > 0 AND reserved_delta = 0)
        OR (operation_kind = 'correct' AND on_hand_delta <> 0 AND reserved_delta = 0)
        OR (operation_kind = 'release' AND on_hand_delta = 0 AND reserved_delta < 0)
        OR (operation_kind = 'consume' AND on_hand_delta = reserved_delta AND reserved_delta < 0)
        OR (operation_kind = 'move' AND on_hand_delta = 0 AND reserved_delta <> 0)
        OR (operation_kind = 'transfer_dispatch' AND on_hand_delta < 0 AND reserved_delta = 0)
        OR (operation_kind IN ('transfer_receive', 'transfer_return') AND on_hand_delta > 0 AND reserved_delta = 0)
    ),
    ADD UNIQUE (store_id, operation_id, stock_id, operation_kind);

ALTER TABLE dsh.stock ADD UNIQUE (store_id, id, item_id);

-- One dispatch and its physical endpoints. Quantity is not duplicated.
CREATE TABLE dsh.stock_transfer (
    store_id uuid NOT NULL,
    dispatch_id uuid NOT NULL,
    source_stock_id uuid NOT NULL,
    destination_stock_id uuid NOT NULL,
    item_id uuid NOT NULL,
    dispatch_kind text GENERATED ALWAYS AS ('transfer_dispatch'::text) STORED,
    PRIMARY KEY (store_id, dispatch_id),
    UNIQUE (store_id, dispatch_id, source_stock_id, destination_stock_id),
    CHECK (source_stock_id <> destination_stock_id),
    FOREIGN KEY (store_id, source_stock_id, item_id) REFERENCES dsh.stock(store_id, id, item_id),
    FOREIGN KEY (store_id, destination_stock_id, item_id) REFERENCES dsh.stock(store_id, id, item_id),
    FOREIGN KEY (store_id, dispatch_id, source_stock_id, dispatch_kind)
        REFERENCES dsh.stock_effect(store_id, operation_id, stock_id, operation_kind)
);

-- Every physical receipt/return consumes outstanding transit once.
-- Endpoints are constrained references, not independently writable facts.
CREATE TABLE dsh.stock_transfer_arrival (
    store_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    dispatch_id uuid NOT NULL,
    source_stock_id uuid NOT NULL,
    destination_stock_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('transfer_receive','transfer_return')),
    stock_id uuid GENERATED ALWAYS AS (
        CASE WHEN kind = 'transfer_receive' THEN destination_stock_id ELSE source_stock_id END
    ) STORED,
    PRIMARY KEY (store_id, operation_id),
    FOREIGN KEY (store_id, dispatch_id, source_stock_id, destination_stock_id)
        REFERENCES dsh.stock_transfer(store_id, dispatch_id, source_stock_id, destination_stock_id),
    FOREIGN KEY (store_id, operation_id, stock_id, kind)
        REFERENCES dsh.stock_effect(store_id, operation_id, stock_id, operation_kind)
);
CREATE INDEX stock_transfer_arrival_dispatch_idx ON dsh.stock_transfer_arrival(store_id, dispatch_id);

COMMIT;
