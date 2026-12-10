-- The immutable movement is the sole source of changes to stock quantities.
-- Refuse unattributed preexisting balances; never synthesize lost history.
BEGIN;

LOCK TABLE dsh.stock, dsh.stock_effect, dsh.reservation IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM dsh.stock s
        WHERE s.on_hand <> (SELECT coalesce(sum(e.on_hand_delta),0) FROM dsh.stock_effect e
                            WHERE (e.store_id,e.stock_id)=(s.store_id,s.id))
           OR s.reserved <> (SELECT coalesce(sum(e.reserved_delta),0) FROM dsh.stock_effect e
                             WHERE (e.store_id,e.stock_id)=(s.store_id,s.id))
           OR s.reserved <> (SELECT coalesce(sum(r.remaining_units),0) FROM dsh.reservation r
                             WHERE (r.store_id,r.stock_id)=(s.store_id,s.id))
    ) THEN
        RAISE EXCEPTION 'unattributed stock or reservation balance: reconcile original evidence before migration'
            USING ERRCODE='23514';
    END IF;
END;
$$;

-- A lock-only UPDATE grant on id permits SELECT FOR UPDATE, not identity
-- mutation. Historical grants on the counters cannot authorize direct writes.
CREATE FUNCTION dsh.guard_stock() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.on_hand <> 0 OR NEW.reserved <> 0 OR NEW.revision <> 1 THEN
            RAISE EXCEPTION 'stock must open empty' USING ERRCODE='23514';
        END IF;
    ELSE
        IF (NEW.store_id,NEW.id,NEW.item_id,NEW.location_id)
            IS DISTINCT FROM (OLD.store_id,OLD.id,OLD.item_id,OLD.location_id) THEN
            RAISE EXCEPTION 'stock identity is immutable' USING ERRCODE='23514';
        END IF;
        IF (NEW.on_hand,NEW.reserved,NEW.revision)
            IS DISTINCT FROM (OLD.on_hand,OLD.reserved,OLD.revision)
           AND (pg_trigger_depth() <> 2 OR current_user <> (
               SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid=TG_RELID
           )) THEN
            RAISE EXCEPTION 'stock counters change only through an attributed movement' USING ERRCODE='42501';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER stock_guard BEFORE INSERT OR UPDATE ON dsh.stock
FOR EACH ROW EXECUTE FUNCTION dsh.guard_stock();

-- Only this owner function materializes stock_effect. Runtime roles never
-- need UPDATE on quantity columns. The fixed search path excludes caller
-- schemas; all application relations are explicitly qualified.
CREATE FUNCTION dsh.project_stock_effect() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    UPDATE dsh.stock s
       SET on_hand=s.on_hand+NEW.on_hand_delta,
           reserved=s.reserved+NEW.reserved_delta,
           revision=s.revision+1
      FROM dsh.inventory_item i
     WHERE (s.store_id,s.id)=(NEW.store_id,NEW.stock_id)
       AND (i.store_id,i.id)=(s.store_id,s.item_id)
       AND NEW.on_hand_delta % i.increment=0
       AND NEW.reserved_delta % i.increment=0
       AND s.on_hand+NEW.on_hand_delta BETWEEN 0 AND i.quantity_limit
       AND s.reserved+NEW.reserved_delta >= 0
       AND (NEW.reserved_delta <= 0 OR NEW.reserved_delta <= s.on_hand-s.reserved)
       AND (NEW.operation_kind <> 'transfer_dispatch' OR s.on_hand+NEW.on_hand_delta >= s.reserved);
    IF NOT FOUND THEN
        RAISE EXCEPTION 'stock effect violates owner quantity policy' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION dsh.project_stock_effect() FROM PUBLIC;

CREATE TRIGGER project_stock_effect AFTER INSERT ON dsh.stock_effect
FOR EACH ROW EXECUTE FUNCTION dsh.project_stock_effect();

-- Validate the live obligation total at transaction completion, not during
-- intermediate steps of a legitimate multi-row operation. Stock row locking
-- serializes competing checks; the existing live-hold index bounds the scan.
CREATE FUNCTION dsh.assert_stock_holds(p_store uuid,p_stock uuid) RETURNS void
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    expected bigint;
    actual numeric;
BEGIN
    SELECT reserved INTO STRICT expected FROM dsh.stock
        WHERE (store_id,id)=(p_store,p_stock) FOR UPDATE;
    SELECT coalesce(sum(remaining_units),0) INTO actual FROM dsh.reservation
        WHERE (store_id,stock_id)=(p_store,p_stock) AND remaining_units>0;
    IF actual <> expected THEN
        RAISE EXCEPTION 'stock reservation conservation failed' USING ERRCODE='23514';
    END IF;
END;
$$;

CREATE FUNCTION dsh.check_stock_holds() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_TABLE_NAME = 'stock' THEN
        PERFORM dsh.assert_stock_holds(NEW.store_id,NEW.id);
    ELSE
        IF TG_OP <> 'INSERT' THEN
            PERFORM dsh.assert_stock_holds(OLD.store_id,OLD.stock_id);
        END IF;
        IF TG_OP <> 'DELETE' THEN
            PERFORM dsh.assert_stock_holds(NEW.store_id,NEW.stock_id);
        END IF;
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER stock_holds_conserved
AFTER INSERT OR UPDATE ON dsh.stock DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION dsh.check_stock_holds();

CREATE CONSTRAINT TRIGGER reservation_stock_conserved
AFTER INSERT OR UPDATE OR DELETE ON dsh.reservation DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION dsh.check_stock_holds();

COMMIT;
