-- Admit physical identities through the existing inventory operation owner.
BEGIN;

ALTER TABLE dsh.inventory_operation
    DROP CONSTRAINT inventory_operation_kind_check,
    DROP CONSTRAINT inventory_operation_hold_reference_check,
    DROP CONSTRAINT inventory_operation_result_check,
    ADD CONSTRAINT inventory_operation_kind_check CHECK (kind IN (
        'reserve', 'receive', 'correct', 'release', 'consume', 'move',
        'create_item', 'create_location', 'open_stock'
    )),
    ADD CONSTRAINT inventory_operation_hold_reference_check CHECK (
        (kind IN ('release', 'consume', 'move') AND reservation_operation_id IS NOT NULL AND reservation_line_id IS NOT NULL)
        OR (kind IN ('reserve', 'receive', 'correct', 'create_item', 'create_location', 'open_stock')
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
        ))
    );

-- Admission changes identity only. The existing stock_effect kind check
-- deliberately does not admit a receipt or reservation effect for it.
COMMIT;
