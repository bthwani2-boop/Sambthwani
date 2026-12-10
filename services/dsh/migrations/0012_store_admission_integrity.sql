-- Native Store draft admission and immutable creation provenance.
BEGIN;
LOCK TABLE dsh.store IN ACCESS EXCLUSIVE MODE;

-- Match the admitted UTF-8 name contract, including Unicode whitespace
-- and control characters. The database is the sole semantic validator.
CREATE FUNCTION dsh.valid_store_draft_name(p_name text) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT SET search_path=pg_catalog,pg_temp AS $$
    SELECT octet_length(p_name) BETWEEN 1 AND 256
        AND p_name = btrim(p_name,U&'\0009\000A\000B\000C\000D\0020\0085\00A0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200A\2028\2029\202F\205F\3000')
        AND (p_name COLLATE "C") !~ U&'[\0001-\001F\007F-\009F]';
$$;
REVOKE ALL ON FUNCTION dsh.valid_store_draft_name(text) FROM PUBLIC;

-- Preserve legacy rows with no recorded admission. Refuse incompatible
-- historical names rather than changing the original intent.
ALTER TABLE dsh.store
    DROP CONSTRAINT store_draft_creation_check,
    ADD CONSTRAINT store_draft_creation_check CHECK (
        (display_name IS NULL AND creation_operation_id IS NULL AND creation_actor_id IS NULL AND creation_relation IS NULL)
        OR (display_name IS NOT NULL AND dsh.valid_store_draft_name(display_name)
            AND creation_operation_id IS NOT NULL AND creation_actor_id IS NOT NULL
            AND creation_relation IS NOT NULL AND creation_relation IN ('DIRECT','MARKETPLACE'))
    );

CREATE FUNCTION dsh.guard_store_identity() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    owner_role name;
BEGIN
    SELECT pg_get_userbyid(relowner) INTO owner_role FROM pg_class WHERE oid=TG_RELID;
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'Store identity history is immutable' USING ERRCODE='55000';
    ELSIF TG_OP='INSERT' THEN
        -- Native admission executes as the owner; migration-owned legacy
        -- fixtures remain a distinct privileged boundary.
        IF current_user<>owner_role THEN
            RAISE EXCEPTION 'Store requires owner admission' USING ERRCODE='42501';
        END IF;
        IF NEW.creation_actor_id IS NOT NULL AND
            (NEW.creation_actor_id IS DISTINCT FROM NEW.owner_person_id OR
             NEW.creation_relation IS DISTINCT FROM NEW.relation) THEN
            RAISE EXCEPTION 'Store admission does not match initial owner and relation' USING ERRCODE='23514';
        END IF;
    ELSE
        IF ROW(NEW.id,NEW.created_at,NEW.display_name,NEW.creation_operation_id,
                NEW.creation_actor_id,NEW.creation_relation,NEW.relation)
            IS DISTINCT FROM ROW(OLD.id,OLD.created_at,OLD.display_name,OLD.creation_operation_id,
                OLD.creation_actor_id,OLD.creation_relation,OLD.relation) THEN
            RAISE EXCEPTION 'Store identity, admission and unadmitted relation transition are immutable' USING ERRCODE='55000';
        END IF;
        -- Current local ownership remains distinct from creation history.
        -- No runtime ownership transition is admitted by this increment.
        IF NEW.owner_person_id IS DISTINCT FROM OLD.owner_person_id AND current_user<>owner_role THEN
            RAISE EXCEPTION 'Store ownership change requires owner authority' USING ERRCODE='42501';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION dsh.guard_store_identity() FROM PUBLIC;
CREATE TRIGGER store_identity_guard BEFORE INSERT OR UPDATE OR DELETE ON dsh.store
FOR EACH ROW EXECUTE FUNCTION dsh.guard_store_identity();

-- The runtime may invoke only this creation operation, not insert arbitrary
-- Store rows. Actor is supplied by the trusted service after Identity
-- verification; the database does not grant or verify a Merchant role.
CREATE FUNCTION dsh.create_store_draft(p_store uuid,p_actor uuid,p_operation uuid,p_name text,p_relation text)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    existing dsh.store%ROWTYPE;
BEGIN
    IF p_store IS NULL OR p_actor IS NULL OR p_operation IS NULL OR
        dsh.valid_store_draft_name(p_name) IS DISTINCT FROM true OR
        p_relation IS NULL OR p_relation NOT IN ('DIRECT','MARKETPLACE') THEN
        RETURN 'invalid';
    END IF;
    INSERT INTO dsh.store(id,owner_person_id,relation,display_name,creation_operation_id,creation_actor_id,creation_relation)
        VALUES(p_store,p_actor,p_relation,p_name,p_operation,p_actor,p_relation) ON CONFLICT DO NOTHING;
    IF FOUND THEN
        RETURN 'created';
    END IF;
    SELECT s.* INTO existing FROM dsh.store s
        WHERE s.creation_actor_id=p_actor AND s.creation_operation_id=p_operation FOR SHARE;
    IF NOT FOUND THEN
        RETURN 'conflict';
    END IF;
    IF existing.owner_person_id<>p_actor THEN
        RETURN 'authority';
    END IF;
    IF existing.id<>p_store OR existing.display_name<>p_name OR existing.creation_relation<>p_relation THEN
        RETURN 'conflict';
    END IF;
    RETURN 'replayed';
END;
$$;
REVOKE ALL ON FUNCTION dsh.create_store_draft(uuid,uuid,uuid,text,text) FROM PUBLIC;
COMMIT;
