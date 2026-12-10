-- One immutable operation owns each newly admitted inventory identity.
BEGIN;
LOCK TABLE dsh.inventory_operation,dsh.inventory_item,dsh.inventory_unit,
    dsh.stock_location,dsh.stock IN ACCESS EXCLUSIVE MODE;

-- Retain legacy identities without inventing admission history. Any recorded
-- admission, however, must exactly match its materialized initial policy.
DO $$
DECLARE
    admission dsh.inventory_operation%ROWTYPE;
    admitted_id uuid;
    consistent boolean;
BEGIN
    IF EXISTS (
        SELECT 1 FROM dsh.inventory_operation
        WHERE outcome='committed' AND kind IN ('create_item','create_location','open_stock')
        GROUP BY store_id,kind,(CASE kind WHEN 'create_item' THEN intent->>'ItemID'
            WHEN 'create_location' THEN intent->>'LocationID' ELSE intent->>'StockID' END)::uuid
        HAVING count(*)>1
    ) THEN
        RAISE EXCEPTION 'duplicate recorded inventory admission' USING ERRCODE='23514';
    END IF;
    FOR admission IN SELECT * FROM dsh.inventory_operation
        WHERE outcome='committed' AND kind IN ('create_item','create_location','open_stock')
    LOOP
        CASE admission.kind
        WHEN 'create_item' THEN
            admitted_id := (admission.intent->>'ItemID')::uuid;
            IF jsonb_typeof(admission.intent->'Units') IS DISTINCT FROM 'object' THEN
                RAISE EXCEPTION 'invalid recorded measure set' USING ERRCODE='23514';
            END IF;
            SELECT EXISTS (
                SELECT 1 FROM dsh.inventory_item i
                WHERE (i.store_id,i.id)=(admission.store_id,admitted_id)
                AND i.canonical_unit=admission.intent->>'CanonicalUnit'
                AND i.increment=(admission.intent->>'Increment')::bigint
                AND i.quantity_limit=(admission.intent->>'Limit')::bigint
                AND i.policy_version=1
            ) AND NOT EXISTS (
                (SELECT unit,numerator,denominator FROM dsh.inventory_unit
                 WHERE (store_id,item_id)=(admission.store_id,admitted_id)
                 EXCEPT ALL SELECT key,(value->>'Numerator')::bigint,(value->>'Denominator')::bigint
                 FROM jsonb_each(admission.intent->'Units'))
                UNION ALL
                (SELECT key,(value->>'Numerator')::bigint,(value->>'Denominator')::bigint
                 FROM jsonb_each(admission.intent->'Units')
                 EXCEPT ALL SELECT unit,numerator,denominator FROM dsh.inventory_unit
                 WHERE (store_id,item_id)=(admission.store_id,admitted_id))
            ) INTO consistent;
        WHEN 'create_location' THEN
            SELECT EXISTS (SELECT 1 FROM dsh.stock_location l
                WHERE (l.store_id,l.id)=(admission.store_id,(admission.intent->>'LocationID')::uuid))
            INTO consistent;
        WHEN 'open_stock' THEN
            SELECT EXISTS (SELECT 1 FROM dsh.stock s
                WHERE (s.store_id,s.id,s.item_id,s.location_id)=(admission.store_id,
                    (admission.intent->>'StockID')::uuid,(admission.intent->>'ItemID')::uuid,
                    (admission.intent->>'LocationID')::uuid))
            INTO consistent;
        END CASE;
        IF consistent IS DISTINCT FROM true THEN
            RAISE EXCEPTION 'inventory identity history differs from recorded admission' USING ERRCODE='23514';
        END IF;
    END LOOP;
END;
$$;

CREATE FUNCTION dsh.guard_inventory_identity() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'inventory identity or measure policy is immutable' USING ERRCODE='55000';
    END IF;
    IF pg_trigger_depth() <> 2 OR current_user <> (
        SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid=TG_RELID
    ) THEN
        RAISE EXCEPTION 'inventory identity requires an attributed admission' USING ERRCODE='42501';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER inventory_item_guard BEFORE INSERT OR UPDATE OR DELETE ON dsh.inventory_item
FOR EACH ROW EXECUTE FUNCTION dsh.guard_inventory_identity();
CREATE TRIGGER inventory_unit_guard BEFORE INSERT OR UPDATE OR DELETE ON dsh.inventory_unit
FOR EACH ROW EXECUTE FUNCTION dsh.guard_inventory_identity();
CREATE TRIGGER stock_location_guard BEFORE INSERT OR UPDATE OR DELETE ON dsh.stock_location
FOR EACH ROW EXECUTE FUNCTION dsh.guard_inventory_identity();

CREATE OR REPLACE FUNCTION dsh.guard_stock() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'stock identity is immutable' USING ERRCODE='55000';
    ELSIF TG_OP='INSERT' THEN
        IF pg_trigger_depth() <> 2 OR current_user <> (
            SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid=TG_RELID
        ) THEN
            RAISE EXCEPTION 'stock requires an attributed admission' USING ERRCODE='42501';
        END IF;
        IF NEW.on_hand<>0 OR NEW.reserved<>0 OR NEW.revision<>1 THEN
            RAISE EXCEPTION 'stock must open empty' USING ERRCODE='23514';
        END IF;
    ELSE
        IF (NEW.store_id,NEW.id,NEW.item_id,NEW.location_id)
            IS DISTINCT FROM (OLD.store_id,OLD.id,OLD.item_id,OLD.location_id) THEN
            RAISE EXCEPTION 'stock identity is immutable' USING ERRCODE='23514';
        END IF;
        IF (NEW.on_hand,NEW.reserved,NEW.revision)
            IS DISTINCT FROM (OLD.on_hand,OLD.reserved,OLD.revision)
           AND (pg_trigger_depth()<>2 OR current_user<>(
               SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid=TG_RELID
           )) THEN
            RAISE EXCEPTION 'stock counters change only through an attributed movement' USING ERRCODE='42501';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER stock_guard ON dsh.stock;
CREATE TRIGGER stock_guard BEFORE INSERT OR UPDATE OR DELETE ON dsh.stock
FOR EACH ROW EXECUTE FUNCTION dsh.guard_stock();

CREATE FUNCTION dsh.project_inventory_identity() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    CASE NEW.kind
    WHEN 'create_item' THEN
        IF jsonb_typeof(NEW.intent->'Units') IS DISTINCT FROM 'object' THEN
            RAISE EXCEPTION 'invalid admitted measure set' USING ERRCODE='23514';
        END IF;
        IF (SELECT count(*) FROM jsonb_each(NEW.intent->'Units'))>64 THEN
            RAISE EXCEPTION 'too many alternate units' USING ERRCODE='23514';
        END IF;
        INSERT INTO dsh.inventory_item(store_id,id,canonical_unit,increment,quantity_limit)
        VALUES(NEW.store_id,(NEW.intent->>'ItemID')::uuid,NEW.intent->>'CanonicalUnit',
            (NEW.intent->>'Increment')::bigint,(NEW.intent->>'Limit')::bigint);
        INSERT INTO dsh.inventory_unit(store_id,item_id,canonical_unit,unit,numerator,denominator)
        SELECT NEW.store_id,(NEW.intent->>'ItemID')::uuid,NEW.intent->>'CanonicalUnit',
            key,(value->>'Numerator')::bigint,(value->>'Denominator')::bigint
        FROM jsonb_each(NEW.intent->'Units');
    WHEN 'create_location' THEN
        INSERT INTO dsh.stock_location(store_id,id)
        VALUES(NEW.store_id,(NEW.intent->>'LocationID')::uuid);
    WHEN 'open_stock' THEN
        INSERT INTO dsh.stock(store_id,id,item_id,location_id)
        VALUES(NEW.store_id,(NEW.intent->>'StockID')::uuid,(NEW.intent->>'ItemID')::uuid,
            (NEW.intent->>'LocationID')::uuid);
    END CASE;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION dsh.project_inventory_identity() FROM PUBLIC;
CREATE TRIGGER project_inventory_identity AFTER INSERT ON dsh.inventory_operation
FOR EACH ROW WHEN (NEW.outcome='committed' AND NEW.kind IN ('create_item','create_location','open_stock'))
EXECUTE FUNCTION dsh.project_inventory_identity();
COMMIT;
