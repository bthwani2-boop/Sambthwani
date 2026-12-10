-- Validate the fixed canonical measure at the same native operation boundary.
-- Retain earlier immutable history; refuse inconsistent records atomically.
BEGIN;
LOCK TABLE dsh.inventory_operation,dsh.stock_effect,dsh.reservation,dsh.stock,
    dsh.inventory_item,dsh.stock_transfer,dsh.stock_transfer_arrival IN ACCESS EXCLUSIVE MODE;

CREATE OR REPLACE FUNCTION dsh.assert_inventory_operation(p_store uuid,p_id uuid) RETURNS void
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    o dsh.inventory_operation%ROWTYPE;
    n bigint;
    hold_units bigint;
    measure dsh.inventory_item%ROWTYPE;
    valid boolean := false;
BEGIN
    SELECT * INTO STRICT o FROM dsh.inventory_operation WHERE (store_id,id)=(p_store,p_id);
    SELECT count(*) INTO n FROM dsh.stock_effect WHERE (store_id,operation_id)=(p_store,p_id);
    -- Every movement command that resolved an item must retain its admitted
    -- exact measure. A missing-dispatch rejection is definitive without a
    -- measure lookup; never reinterpret it through a later dispatch.
    IF o.kind IN ('receive','correct','release','consume','move') THEN
        IF o.kind IN ('receive','correct') THEN
            SELECT i.* INTO measure FROM dsh.stock s JOIN dsh.inventory_item i
                ON (i.store_id,i.id)=(s.store_id,s.item_id)
            WHERE (s.store_id,s.id)=(p_store,(o.intent#>>'{Intent,StockID}')::uuid);
        ELSE
            SELECT i.* INTO measure FROM dsh.reservation r JOIN dsh.stock s
                ON (s.store_id,s.id)=(r.store_id,r.stock_id)
                JOIN dsh.inventory_item i ON (i.store_id,i.id)=(s.store_id,s.item_id)
            WHERE (r.store_id,r.operation_id,r.line_id)=(p_store,o.reservation_operation_id,o.reservation_line_id);
            IF o.reservation_operation_id IS DISTINCT FROM (o.intent#>>'{Intent,OperationID}')::uuid
                OR o.reservation_line_id IS DISTINCT FROM o.intent#>>'{Intent,LineID}' THEN
                RAISE EXCEPTION 'invalid original hold reference' USING ERRCODE='23514';
            END IF;
        END IF;
        hold_units := (o.intent#>>'{Intent,Units}')::bigint;
        IF measure.id IS NULL OR o.intent->'Unit' IS DISTINCT FROM to_jsonb(measure.canonical_unit)
            OR (o.intent->'PolicyVersion')::text IS DISTINCT FROM measure.policy_version::text
            OR (o.intent#>'{Intent,Units}')::text IS DISTINCT FROM hold_units::text
            OR (hold_units BETWEEN (CASE WHEN o.kind='correct' THEN 0 ELSE 1 END) AND measure.quantity_limit
                AND hold_units%measure.increment=0) IS NOT TRUE THEN
            RAISE EXCEPTION 'invalid canonical movement measure' USING ERRCODE='23514';
        END IF;
        -- The original hold's fixed item remains the measure owner after
        -- relocation. Historical effects must reference that same item.
        IF EXISTS (
            SELECT 1 FROM dsh.stock_effect e JOIN dsh.stock s
                ON (s.store_id,s.id)=(e.store_id,e.stock_id)
            WHERE (e.store_id,e.operation_id)=(p_store,p_id) AND s.item_id<>measure.id
        ) THEN
            RAISE EXCEPTION 'movement effect references a different measure owner' USING ERRCODE='23514';
        END IF;
    ELSIF o.kind IN ('transfer_dispatch','transfer_receive','transfer_return') THEN
        hold_units := (o.intent->>'Units')::bigint;
        IF (o.intent->'Units')::text IS DISTINCT FROM hold_units::text
            OR (hold_units>0) IS NOT TRUE THEN
            RAISE EXCEPTION 'invalid canonical transit measure' USING ERRCODE='23514';
        END IF;
        IF o.kind='transfer_dispatch' THEN
            SELECT i.* INTO measure FROM dsh.stock s JOIN dsh.inventory_item i
                ON (i.store_id,i.id)=(s.store_id,s.item_id)
            WHERE (s.store_id,s.id)=(p_store,(o.intent->>'Source')::uuid);
        ELSIF o.reason IS DISTINCT FROM 'reference_unavailable' THEN
            SELECT i.* INTO measure FROM dsh.stock_transfer t JOIN dsh.inventory_item i
                ON (i.store_id,i.id)=(t.store_id,t.item_id)
            WHERE (t.store_id,t.dispatch_id)=(p_store,(o.intent->>'DispatchID')::uuid);
        END IF;
        IF o.reason IS DISTINCT FROM 'reference_unavailable' AND
            (measure.id IS NULL OR
             (hold_units BETWEEN 1 AND measure.quantity_limit AND hold_units%measure.increment=0) IS NOT TRUE) THEN
            RAISE EXCEPTION 'invalid canonical transit measure' USING ERRCODE='23514';
        END IF;
    END IF;
    IF o.kind='reserve' THEN
        IF jsonb_typeof(o.intent#>'{Demand,Lines}') IS DISTINCT FROM 'array' THEN
            RAISE EXCEPTION 'invalid canonical reservation measure' USING ERRCODE='23514';
        END IF;
        -- Go owns exact input conversion. The database closes the persisted
        -- canonical representation against fixed Store-local item policies.
        -- Derive the total and policy sets from the lines, not caller summaries.
        WITH lines AS (
            SELECT x."LineID" line_id,x."StockID"::uuid stock_id,x."Unit" unit,x."Quanta" units,
                   i.id item_id,i.canonical_unit,i.increment,i.quantity_limit,i.policy_version
            FROM jsonb_to_recordset(o.intent#>'{Demand,Lines}')
                AS x("LineID" text,"StockID" text,"Unit" text,"Quanta" bigint)
            LEFT JOIN dsh.stock s ON (s.store_id,s.id)=(p_store,x."StockID"::uuid)
            LEFT JOIN dsh.inventory_item i ON (i.store_id,i.id)=(s.store_id,s.item_id)
        ), totals AS (
            SELECT stock_id,canonical_unit,policy_version,quantity_limit,sum(units) units
            FROM lines GROUP BY stock_id,canonical_unit,policy_version,quantity_limit
        ), effects AS (
            SELECT stock_id,reserved_delta::numeric units FROM dsh.stock_effect
            WHERE (store_id,operation_id)=(p_store,p_id)
        ), holds AS (
            SELECT r.line_id,r.original_units units,s.item_id,r.remaining_units
            FROM dsh.reservation r JOIN dsh.stock s ON (s.store_id,s.id)=(r.store_id,r.stock_id)
            WHERE (r.store_id,r.operation_id)=(p_store,p_id)
        )
        SELECT
            (SELECT count(*)>0 AND count(*)=count(DISTINCT line_id)
             AND bool_and((line_id<>'' AND octet_length(line_id)<=128 AND line_id=btrim(line_id)
                 AND item_id IS NOT NULL AND unit=canonical_unit AND units BETWEEN 1 AND quantity_limit
                 AND units%increment=0) IS TRUE) FROM lines)
            AND NOT EXISTS (SELECT 1 FROM totals WHERE (units BETWEEN 1 AND quantity_limit) IS NOT TRUE)
            -- JSONB text preserves numeric representation as well as array order.
            -- This rejects coercible strings, fractional representations, extra
            -- fields and noncanonical ordering that would break exact replay.
            AND o.intent::text=jsonb_build_object(
                'Demand',jsonb_build_object(
                    'Lines',(SELECT jsonb_agg(jsonb_build_object('LineID',line_id,'StockID',stock_id,
                        'Unit',canonical_unit,'Quanta',units) ORDER BY line_id COLLATE "C") FROM lines),
                    'Totals',(SELECT jsonb_agg(jsonb_build_object('StockID',stock_id,'Unit',canonical_unit,
                        'Quanta',units) ORDER BY stock_id) FROM totals)),
                'Policies',(SELECT jsonb_agg(jsonb_build_object('StockID',stock_id,
                    'Version',policy_version) ORDER BY stock_id) FROM totals))::text
            AND (CASE WHEN o.outcome='rejected' THEN n=0 AND NOT EXISTS (SELECT 1 FROM holds)
                ELSE n>0 AND NOT EXISTS (
                    (SELECT stock_id,units FROM totals EXCEPT ALL SELECT * FROM effects)
                    UNION ALL (SELECT * FROM effects EXCEPT ALL SELECT stock_id,units FROM totals)
                ) AND NOT EXISTS (
                    (SELECT line_id,units,item_id FROM lines EXCEPT ALL SELECT line_id,units,item_id FROM holds)
                    UNION ALL (SELECT line_id,units,item_id FROM holds EXCEPT ALL SELECT line_id,units,item_id FROM lines)
                ) AND NOT EXISTS (
                    SELECT 1 FROM holds h JOIN lines l USING (line_id)
                    WHERE h.remaining_units%l.increment<>0
                ) END) INTO valid;
        IF valid IS DISTINCT FROM true THEN
            RAISE EXCEPTION 'invalid canonical reservation measure or effects' USING ERRCODE='23514';
        END IF;
    ELSIF o.outcome='rejected' OR o.kind IN ('create_item','create_location','open_stock') THEN
        valid := n=0;
    ELSIF o.kind IN ('receive','correct') THEN
        valid := n=1 AND EXISTS (
            SELECT 1 FROM dsh.stock_effect e WHERE (e.store_id,e.operation_id)=(p_store,p_id)
            AND e.stock_id=(o.intent#>>'{Intent,StockID}')::uuid
            AND (o.kind='correct' OR e.on_hand_delta=(o.intent#>>'{Intent,Units}')::bigint)
        );
    ELSIF o.kind IN ('release','consume','move') THEN
        hold_units := (o.intent#>>'{Intent,Units}')::bigint;
        valid := hold_units>0
            AND o.reservation_operation_id=(o.intent#>>'{Intent,OperationID}')::uuid
            AND o.reservation_line_id=o.intent#>>'{Intent,LineID}'
            AND EXISTS (
                SELECT 1 FROM dsh.stock_effect e WHERE (e.store_id,e.operation_id)=(p_store,p_id)
                AND e.reserved_delta=-hold_units
            )
            AND (CASE WHEN o.kind='move' THEN n=2 AND EXISTS (
                SELECT 1 FROM dsh.stock_effect src JOIN dsh.stock_effect dst
                    ON (dst.store_id,dst.operation_id)=(src.store_id,src.operation_id)
                JOIN dsh.stock s ON (s.store_id,s.id)=(src.store_id,src.stock_id)
                JOIN dsh.stock d ON (d.store_id,d.id)=(dst.store_id,dst.stock_id)
                WHERE (src.store_id,src.operation_id)=(p_store,p_id)
                AND src.reserved_delta=-hold_units AND dst.reserved_delta=hold_units
                AND dst.stock_id=(o.intent#>>'{Intent,Destination}')::uuid
                AND s.item_id=d.item_id
            ) ELSE n=1 END);
    ELSIF o.kind='transfer_dispatch' THEN
        valid := n=1 AND EXISTS (
            SELECT 1 FROM dsh.stock_transfer t JOIN dsh.stock_effect e
                ON (e.store_id,e.operation_id,e.stock_id)=(t.store_id,t.dispatch_id,t.source_stock_id)
            WHERE (t.store_id,t.dispatch_id)=(p_store,p_id)
            AND t.source_stock_id=(o.intent->>'Source')::uuid
            AND t.destination_stock_id=(o.intent->>'Destination')::uuid
            AND e.on_hand_delta=-(o.intent->>'Units')::bigint
        );
    ELSIF o.kind IN ('transfer_receive','transfer_return') THEN
        valid := n=1 AND EXISTS (
            SELECT 1 FROM dsh.stock_transfer_arrival a JOIN dsh.stock_effect e
                ON (e.store_id,e.operation_id,e.stock_id)=(a.store_id,a.operation_id,a.stock_id)
            WHERE (a.store_id,a.operation_id)=(p_store,p_id)
            AND a.dispatch_id=(o.intent->>'DispatchID')::uuid
            AND e.on_hand_delta=(o.intent->>'Units')::bigint
        );
    END IF;
    IF valid IS DISTINCT FROM true THEN
        RAISE EXCEPTION 'inventory operation effects do not match recorded intent' USING ERRCODE='23514';
    END IF;
END;
$$;

-- Reuse the original closure function for historical and future operations.
DO $$
DECLARE o record;
BEGIN
    -- The existing effect projection enforces these invariants for new
    -- movements. Older balances and effects must also satisfy them.
    IF EXISTS (
        SELECT 1 FROM dsh.stock s JOIN dsh.inventory_item i
            ON (i.store_id,i.id)=(s.store_id,s.item_id)
        WHERE s.on_hand>i.quantity_limit OR s.reserved>i.quantity_limit
            OR s.on_hand%i.increment<>0 OR s.reserved%i.increment<>0
    ) OR EXISTS (
        SELECT 1 FROM dsh.stock_effect e JOIN dsh.stock s
            ON (s.store_id,s.id)=(e.store_id,e.stock_id)
            JOIN dsh.inventory_item i ON (i.store_id,i.id)=(s.store_id,s.item_id)
        WHERE e.on_hand_delta%i.increment<>0 OR e.reserved_delta%i.increment<>0
            OR abs(e.on_hand_delta::numeric)>i.quantity_limit
            OR abs(e.reserved_delta::numeric)>i.quantity_limit
    ) THEN
        RAISE EXCEPTION 'historical stock measure inconsistent' USING ERRCODE='23514';
    END IF;
    FOR o IN SELECT store_id,id FROM dsh.inventory_operation LOOP
        PERFORM dsh.assert_inventory_operation(o.store_id,o.id);
    END LOOP;
END;
$$;
COMMIT;
