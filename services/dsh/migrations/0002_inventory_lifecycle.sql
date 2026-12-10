-- Extend the existing inventory owner without replacing its recorded history.
BEGIN;

ALTER TABLE dsh.stock ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0);

ALTER TABLE dsh.inventory_operation
    DROP CONSTRAINT inventory_operation_kind_check,
    DROP CONSTRAINT inventory_operation_check,
    ADD COLUMN reservation_operation_id uuid,
    ADD COLUMN reservation_line_id text,
    ADD CONSTRAINT inventory_operation_kind_check CHECK (kind IN ('reserve', 'receive', 'correct', 'release', 'consume', 'move')),
    ADD CONSTRAINT inventory_operation_hold_reference_check CHECK (
        (kind IN ('release', 'consume', 'move') AND reservation_operation_id IS NOT NULL AND reservation_line_id IS NOT NULL)
        OR (kind IN ('reserve', 'receive', 'correct') AND reservation_operation_id IS NULL AND reservation_line_id IS NULL)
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
        ))
    ),
    ADD UNIQUE (store_id, id, outcome, kind),
    ADD FOREIGN KEY (store_id, reservation_operation_id, reservation_line_id)
        REFERENCES dsh.reservation(store_id, operation_id, line_id);

ALTER TABLE dsh.stock_effect
    DROP CONSTRAINT stock_effect_check,
    DROP CONSTRAINT stock_effect_store_id_operation_id_operation_outcome_fkey,
    ADD COLUMN operation_kind text NOT NULL DEFAULT 'reserve',
    ADD FOREIGN KEY (store_id, operation_id, operation_outcome, operation_kind)
        REFERENCES dsh.inventory_operation(store_id, id, outcome, kind),
    ADD CONSTRAINT stock_effect_kind_check CHECK (
        (operation_kind = 'reserve' AND on_hand_delta = 0 AND reserved_delta > 0)
        OR (operation_kind = 'receive' AND on_hand_delta > 0 AND reserved_delta = 0)
        OR (operation_kind = 'correct' AND on_hand_delta <> 0 AND reserved_delta = 0)
        OR (operation_kind = 'release' AND on_hand_delta = 0 AND reserved_delta < 0)
        OR (operation_kind = 'consume' AND on_hand_delta = reserved_delta AND reserved_delta < 0)
        OR (operation_kind = 'move' AND on_hand_delta = 0 AND reserved_delta <> 0)
    );

ALTER TABLE dsh.reservation
    DROP CONSTRAINT reservation_store_id_operation_id_operation_outcome_fkey,
    ADD COLUMN operation_kind text GENERATED ALWAYS AS ('reserve'::text) STORED,
    ADD FOREIGN KEY (store_id, operation_id, operation_outcome, operation_kind)
        REFERENCES dsh.inventory_operation(store_id, id, outcome, kind);

ALTER TABLE dsh.inventory_operation DROP CONSTRAINT inventory_operation_store_id_id_outcome_key;

COMMIT;
