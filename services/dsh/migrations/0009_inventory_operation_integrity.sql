-- Close every committed physical operation over its immutable effects.
-- Reservation rows are projections of those effects, not an independent writer.
BEGIN;

LOCK TABLE dsh.inventory_operation,dsh.stock_effect,dsh.reservation,
    dsh.stock,dsh.stock_transfer,dsh.stock_transfer_arrival IN ACCESS EXCLUSIVE MODE;

CREATE FUNCTION dsh.assert_inventory_operation(p_store uuid,p_id uuid) RETURNS void
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    o dsh.inventory_operation%ROWTYPE;
    n bigint;
    hold_units bigint;
    valid boolean := false;
BEGIN
    SELECT * INTO STRICT o FROM dsh.inventory_operation WHERE (store_id,id)=(p_store,p_id);
    SELECT count(*) INTO n FROM dsh.stock_effect WHERE (store_id,operation_id)=(p_store,p_id);
    IF o.outcome='rejected' OR o.kind IN ('create_item','create_location','open_stock') THEN
        valid := n=0;
    ELSIF o.kind='reserve' THEN
        IF jsonb_typeof(o.intent#>'{Demand,Lines}') IS DISTINCT FROM 'array'
           OR jsonb_typeof(o.intent#>'{Demand,Totals}') IS DISTINCT FROM 'array' THEN
            RAISE EXCEPTION 'invalid committed stock intent' USING ERRCODE='23514';
        END IF;
        -- Compare both directions, including multiplicity. Derive totals from
        -- the original lines; do not trust a separately writable summary.
        WITH lines AS (
            SELECT x."LineID" line_id,x."StockID"::uuid stock_id,x."Quanta" units
            FROM jsonb_to_recordset(o.intent#>'{Demand,Lines}')
                AS x("LineID" text,"StockID" text,"Quanta" bigint)
        ), totals AS (
            SELECT stock_id,sum(units) units FROM lines GROUP BY stock_id
        ), recorded_totals AS (
            SELECT x."StockID"::uuid stock_id,x."Quanta"::numeric units
            FROM jsonb_to_recordset(o.intent#>'{Demand,Totals}')
                AS x("StockID" text,"Quanta" bigint)
        ), effects AS (
            SELECT stock_id,reserved_delta::numeric units FROM dsh.stock_effect
            WHERE (store_id,operation_id)=(p_store,p_id)
        ), holds AS (
            SELECT line_id,original_units units FROM dsh.reservation
            WHERE (store_id,operation_id)=(p_store,p_id)
        )
        SELECT n>0 AND NOT EXISTS (
            (SELECT * FROM totals EXCEPT ALL SELECT * FROM effects)
            UNION ALL (SELECT * FROM effects EXCEPT ALL SELECT * FROM totals)
            UNION ALL (SELECT * FROM totals EXCEPT ALL SELECT * FROM recorded_totals)
            UNION ALL (SELECT * FROM recorded_totals EXCEPT ALL SELECT * FROM totals)
        ) AND NOT EXISTS (
            (SELECT line_id,units FROM lines EXCEPT ALL SELECT * FROM holds)
            UNION ALL (SELECT * FROM holds EXCEPT ALL SELECT line_id,units FROM lines)
        ) INTO valid;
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

-- Verify existing history without inventing events or changing past records.
DO $$
DECLARE o record;
BEGIN
    FOR o IN SELECT store_id,id FROM dsh.inventory_operation LOOP
        PERFORM dsh.assert_inventory_operation(o.store_id,o.id);
    END LOOP;
    IF EXISTS (
        SELECT 1 FROM dsh.stock_transfer t JOIN dsh.stock_effect e
            ON (e.store_id,e.operation_id,e.stock_id)=(t.store_id,t.dispatch_id,t.source_stock_id)
        WHERE -e.on_hand_delta < (
            SELECT coalesce(sum(ae.on_hand_delta),0) FROM dsh.stock_transfer_arrival a
            JOIN dsh.stock_effect ae ON (ae.store_id,ae.operation_id,ae.stock_id)=(a.store_id,a.operation_id,a.stock_id)
            WHERE (a.store_id,a.dispatch_id)=(t.store_id,t.dispatch_id)
        )
    ) THEN
        RAISE EXCEPTION 'historical transit quantity inconsistent' USING ERRCODE='23514';
    END IF;
END;
$$;

CREATE FUNCTION dsh.check_inventory_operation() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    PERFORM dsh.assert_inventory_operation(NEW.store_id,NEW.id);
    RETURN NULL;
END;
$$;
CREATE CONSTRAINT TRIGGER inventory_operation_complete
AFTER INSERT ON dsh.inventory_operation DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION dsh.check_inventory_operation();


CREATE FUNCTION dsh.reject_inventory_history_change() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'inventory history is immutable' USING ERRCODE='55000';
END;
$$;
CREATE TRIGGER inventory_operation_immutable BEFORE UPDATE OR DELETE ON dsh.inventory_operation
FOR EACH ROW EXECUTE FUNCTION dsh.reject_inventory_history_change();
CREATE TRIGGER stock_effect_immutable BEFORE UPDATE OR DELETE ON dsh.stock_effect
FOR EACH ROW EXECUTE FUNCTION dsh.reject_inventory_history_change();
CREATE TRIGGER stock_transfer_immutable BEFORE UPDATE OR DELETE ON dsh.stock_transfer
FOR EACH ROW EXECUTE FUNCTION dsh.reject_inventory_history_change();
CREATE TRIGGER stock_transfer_arrival_immutable BEFORE UPDATE OR DELETE ON dsh.stock_transfer_arrival
FOR EACH ROW EXECUTE FUNCTION dsh.reject_inventory_history_change();

CREATE FUNCTION dsh.guard_reservation_projection() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF TG_OP='DELETE' OR pg_trigger_depth()<>2 OR current_user<>(
        SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid=TG_RELID
    ) THEN
        RAISE EXCEPTION 'reservation changes only through an attributed stock effect' USING ERRCODE='42501';
    END IF;
    IF TG_OP='UPDATE' AND (NEW.store_id,NEW.operation_id,NEW.line_id,NEW.original_units)
        IS DISTINCT FROM (OLD.store_id,OLD.operation_id,OLD.line_id,OLD.original_units) THEN
        RAISE EXCEPTION 'original reservation identity and amount are immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER reservation_projection_guard BEFORE INSERT OR UPDATE OR DELETE ON dsh.reservation
FOR EACH ROW EXECUTE FUNCTION dsh.guard_reservation_projection();

-- Replace the stock projection in place, retaining its sole writer and
-- owner-local transaction. Business eligibility still belongs to Go.
CREATE OR REPLACE FUNCTION dsh.project_stock_effect() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    o dsh.inventory_operation%ROWTYPE;
    source_id uuid;
    destination_id uuid;
    units bigint;
    n bigint;
BEGIN
    -- The native owner protocol uses READ COMMITTED and explicit row locks.
    -- An unsupported isolation mode must not weaken aggregate transit checks.
    IF current_setting('transaction_isolation')<>'read committed' THEN
        RAISE EXCEPTION 'inventory effect requires the admitted read committed lock protocol' USING ERRCODE='25000';
    END IF;
    SELECT * INTO STRICT o FROM dsh.inventory_operation WHERE (store_id,id)=(NEW.store_id,NEW.operation_id);
    -- Reserve effects are keyed by each original demanded stock; move has
    -- exactly two. All other physical operations have one immutable effect.
    -- Together with commit-time closure this excludes later appends without
    -- scanning an entire multi-stock operation for each inserted effect.
    IF NEW.operation_kind NOT IN ('reserve','move') AND
        (SELECT count(*) FROM dsh.stock_effect WHERE (store_id,operation_id)=(NEW.store_id,NEW.operation_id))<>1 THEN
        RAISE EXCEPTION 'physical operation already has its effect' USING ERRCODE='23514';
    END IF;
    UPDATE dsh.stock s
       SET on_hand=s.on_hand+NEW.on_hand_delta,reserved=s.reserved+NEW.reserved_delta,revision=s.revision+1
      FROM dsh.inventory_item i
     WHERE (s.store_id,s.id)=(NEW.store_id,NEW.stock_id)
       AND (i.store_id,i.id)=(s.store_id,s.item_id)
       AND NEW.on_hand_delta%i.increment=0 AND NEW.reserved_delta%i.increment=0
       AND s.on_hand+NEW.on_hand_delta BETWEEN 0 AND i.quantity_limit
       AND s.reserved+NEW.reserved_delta>=0
       AND (NEW.reserved_delta<=0 OR NEW.reserved_delta<=s.on_hand-s.reserved)
       AND (NEW.operation_kind<>'correct' OR (
           s.revision=(o.intent#>>'{Intent,ExpectedRevision}')::bigint
           AND s.on_hand+NEW.on_hand_delta=(o.intent#>>'{Intent,Units}')::bigint))
       AND (NEW.operation_kind<>'transfer_dispatch' OR (
           s.on_hand+NEW.on_hand_delta>=s.reserved
           AND s.revision=(o.intent->>'ExpectedRevision')::bigint));
    IF NOT FOUND THEN
        RAISE EXCEPTION 'stock effect violates owner quantity or revision policy' USING ERRCODE='23514';
    END IF;
    IF NEW.operation_kind='reserve' THEN
        INSERT INTO dsh.reservation(store_id,operation_id,line_id,stock_id,original_units,remaining_units)
        SELECT NEW.store_id,NEW.operation_id,x."LineID",NEW.stock_id,x."Quanta",x."Quanta"
        FROM jsonb_to_recordset(o.intent#>'{Demand,Lines}')
            AS x("LineID" text,"StockID" text,"Quanta" bigint)
        WHERE x."StockID"::uuid=NEW.stock_id;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'stock effect has no original reservation line' USING ERRCODE='23514';
        END IF;
    ELSIF NEW.operation_kind IN ('release','consume') THEN
        UPDATE dsh.reservation SET remaining_units=remaining_units+NEW.reserved_delta
        WHERE (store_id,operation_id,line_id)=(NEW.store_id,o.reservation_operation_id,o.reservation_line_id)
        AND stock_id=NEW.stock_id AND remaining_units>=-NEW.reserved_delta;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'stock effect does not match live original hold' USING ERRCODE='23514';
        END IF;
    ELSIF NEW.operation_kind='move' THEN
        SELECT count(*) INTO n FROM dsh.stock_effect WHERE (store_id,operation_id)=(NEW.store_id,NEW.operation_id);
        IF n=2 THEN
            units := (o.intent#>>'{Intent,Units}')::bigint;
            SELECT src.stock_id,dst.stock_id INTO source_id,destination_id
            FROM dsh.stock_effect src JOIN dsh.stock_effect dst
                ON (dst.store_id,dst.operation_id)=(src.store_id,src.operation_id)
            JOIN dsh.stock s ON (s.store_id,s.id)=(src.store_id,src.stock_id)
            JOIN dsh.stock d ON (d.store_id,d.id)=(dst.store_id,dst.stock_id)
            WHERE (src.store_id,src.operation_id)=(NEW.store_id,NEW.operation_id)
            AND src.reserved_delta=-units AND dst.reserved_delta=units
            AND dst.stock_id=(o.intent#>>'{Intent,Destination}')::uuid AND s.item_id=d.item_id;
            IF NOT FOUND THEN
                RAISE EXCEPTION 'relocation effects do not match original intent' USING ERRCODE='23514';
            END IF;
            UPDATE dsh.reservation SET stock_id=destination_id
            WHERE (store_id,operation_id,line_id)=(NEW.store_id,o.reservation_operation_id,o.reservation_line_id)
            AND stock_id=source_id AND remaining_units=units;
            IF NOT FOUND THEN
                RAISE EXCEPTION 'relocation does not match live original hold' USING ERRCODE='23514';
            END IF;
        ELSIF n<>1 THEN
            RAISE EXCEPTION 'relocation has unexpected effects' USING ERRCODE='23514';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

-- All arrivals for one dispatch serialize on its immutable header. The
-- subsequent query observes the latest committed arrival set under READ COMMITTED.
CREATE FUNCTION dsh.assert_transfer_arrival() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    outstanding numeric;
BEGIN
    IF current_setting('transaction_isolation')<>'read committed' THEN
        RAISE EXCEPTION 'arrival requires the admitted read committed lock protocol' USING ERRCODE='25000';
    END IF;
    PERFORM 1 FROM dsh.stock_transfer WHERE (store_id,dispatch_id)=(NEW.store_id,NEW.dispatch_id) FOR NO KEY UPDATE;
    SELECT -e.on_hand_delta-coalesce((
        SELECT sum(ae.on_hand_delta) FROM dsh.stock_transfer_arrival a JOIN dsh.stock_effect ae
            ON (ae.store_id,ae.operation_id,ae.stock_id)=(a.store_id,a.operation_id,a.stock_id)
        WHERE (a.store_id,a.dispatch_id)=(NEW.store_id,NEW.dispatch_id)
    ),0) INTO STRICT outstanding
    FROM dsh.stock_transfer t JOIN dsh.stock_effect e
        ON (e.store_id,e.operation_id,e.stock_id)=(t.store_id,t.dispatch_id,t.source_stock_id)
    WHERE (t.store_id,t.dispatch_id)=(NEW.store_id,NEW.dispatch_id);
    IF outstanding<0 THEN
        RAISE EXCEPTION 'arrival exceeds original dispatch quantity' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION dsh.assert_transfer_arrival() FROM PUBLIC;
CREATE TRIGGER transfer_arrival_conserved AFTER INSERT ON dsh.stock_transfer_arrival
FOR EACH ROW EXECUTE FUNCTION dsh.assert_transfer_arrival();

COMMIT;
