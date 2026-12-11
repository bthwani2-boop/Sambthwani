-- Native currency decision admission and original-outcome readback.
BEGIN;
LOCK TABLE wlt.currency,wlt.currency_policy,wlt.currency_proposal,wlt.currency_review IN ACCESS EXCLUSIVE MODE;

-- The owner is the sole semantic validator. Match the previous admitted
-- UTF-8 evidence contract without altering retained legacy policy references.
CREATE FUNCTION wlt.valid_currency_evidence(p_text text) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT SET search_path=pg_catalog,pg_temp AS $$
    SELECT octet_length(p_text) BETWEEN 1 AND 256
        AND p_text = btrim(p_text,U&'\0009\000A\000B\000C\000D\0020\0085\00A0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200A\2028\2029\202F\205F\3000')
        AND (p_text COLLATE "C") !~ U&'[\0001-\001F\007F-\009F]';
$$;
REVOKE ALL ON FUNCTION wlt.valid_currency_evidence(text) FROM PUBLIC;

-- Validate existing decision history. Refuse incompatible rows; never
-- manufacture an approval or silently rewrite historical evidence.
ALTER TABLE wlt.currency_proposal
    DROP CONSTRAINT currency_proposal_decision_reference_check,
    ADD CONSTRAINT currency_proposal_reference_valid
        CHECK (wlt.valid_currency_evidence(decision_reference));
ALTER TABLE wlt.currency_review
    DROP CONSTRAINT currency_review_evidence_check,
    ADD CONSTRAINT currency_review_evidence_valid
        CHECK (wlt.valid_currency_evidence(evidence));

-- A superseded proposal is legitimate; a missing predecessor is not.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM wlt.currency_proposal p
        WHERE p.version>1 AND NOT EXISTS (
            SELECT 1 FROM wlt.currency_policy v
            WHERE v.currency_id=p.currency_id AND v.version=p.version-1
        )
    ) THEN
        RAISE EXCEPTION 'currency proposal history skips its predecessor' USING ERRCODE='23514';
    END IF;
END;
$$;

-- Enforce owner-only admission even if a legacy direct INSERT grant was
-- retained accidentally. The migration owner is the trusted DDL boundary.
CREATE FUNCTION wlt.require_currency_owner() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF current_user <> (SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid=TG_RELID) THEN
        RAISE EXCEPTION 'currency records require native owner admission' USING ERRCODE='42501';
    END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION wlt.require_currency_owner() FROM PUBLIC;
CREATE TRIGGER currency_owner_admission BEFORE INSERT ON wlt.currency
    FOR EACH ROW EXECUTE FUNCTION wlt.require_currency_owner();
CREATE TRIGGER currency_proposal_owner_admission BEFORE INSERT ON wlt.currency_proposal
    FOR EACH ROW EXECUTE FUNCTION wlt.require_currency_owner();
CREATE TRIGGER currency_review_owner_admission BEFORE INSERT ON wlt.currency_review
    FOR EACH ROW EXECUTE FUNCTION wlt.require_currency_owner();
CREATE TRIGGER currency_policy_owner_admission BEFORE INSERT ON wlt.currency_policy
    FOR EACH ROW EXECUTE FUNCTION wlt.require_currency_owner();

CREATE TRIGGER currency_no_truncate BEFORE TRUNCATE ON wlt.currency
    FOR EACH STATEMENT EXECUTE FUNCTION wlt.reject_currency_history_change();
CREATE TRIGGER currency_policy_no_truncate BEFORE TRUNCATE ON wlt.currency_policy
    FOR EACH STATEMENT EXECUTE FUNCTION wlt.reject_currency_history_change();
CREATE TRIGGER currency_proposal_no_truncate BEFORE TRUNCATE ON wlt.currency_proposal
    FOR EACH STATEMENT EXECUTE FUNCTION wlt.reject_currency_history_change();
CREATE TRIGGER currency_review_no_truncate BEFORE TRUNCATE ON wlt.currency_review
    FOR EACH STATEMENT EXECUTE FUNCTION wlt.reject_currency_history_change();

-- Actor is a verified principal supplied by the trusted WLT service after
-- current Identity authorization. A database command role does not itself
-- establish a person's authority. Provision distinct execute-only roles.
CREATE FUNCTION wlt.propose_currency(p_actor uuid,p_id uuid,p_currency uuid,p_expected bigint,
    p_max_minor bigint,p_admitted boolean,p_reference text) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    existing wlt.currency_proposal%ROWTYPE;
    current_version bigint;
BEGIN
    IF p_actor IS NULL OR p_id IS NULL OR p_currency IS NULL OR p_expected IS NULL
        OR p_expected<0 OR p_expected=9223372036854775807 OR p_max_minor IS NULL
        OR p_max_minor<=0 OR p_admitted IS NULL OR
        wlt.valid_currency_evidence(p_reference) IS DISTINCT FROM true THEN
        RETURN 'invalid';
    END IF;

    SELECT p.* INTO existing FROM wlt.currency_proposal p WHERE p.id=p_id;
    IF NOT FOUND THEN
        PERFORM c.id FROM wlt.currency c WHERE c.id=p_currency FOR NO KEY UPDATE;
        IF NOT FOUND THEN RETURN 'unavailable'; END IF;
        -- A competing writer may have committed while the currency was locked.
        SELECT p.* INTO existing FROM wlt.currency_proposal p WHERE p.id=p_id;
        IF NOT FOUND THEN
            SELECT coalesce(max(p.version),0) INTO current_version
                FROM wlt.currency_policy p WHERE p.currency_id=p_currency;
            IF current_version<>p_expected THEN RETURN 'stale'; END IF;
            INSERT INTO wlt.currency_proposal(id,currency_id,version,max_minor,admitted,decision_reference,proposed_by)
                VALUES(p_id,p_currency,p_expected+1,p_max_minor,p_admitted,p_reference,p_actor)
                ON CONFLICT DO NOTHING;
            IF FOUND THEN RETURN 'committed'; END IF;
            -- The unique operation identity also serializes a conflicting
            -- submission against another currency.
            SELECT p.* INTO STRICT existing FROM wlt.currency_proposal p WHERE p.id=p_id;
        END IF;
    END IF;
    IF ROW(existing.currency_id,existing.version,existing.max_minor,existing.admitted,
        existing.decision_reference,existing.proposed_by)
        IS DISTINCT FROM ROW(p_currency,p_expected+1,p_max_minor,p_admitted,p_reference,p_actor) THEN
        RETURN 'conflict';
    END IF;
    RETURN 'replayed';
END;
$$;
REVOKE ALL ON FUNCTION wlt.propose_currency(uuid,uuid,uuid,bigint,bigint,boolean,text) FROM PUBLIC;

CREATE FUNCTION wlt.review_currency(p_actor uuid,p_id uuid,p_proposal uuid,p_approved boolean,p_evidence text)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    proposal wlt.currency_proposal%ROWTYPE;
    existing wlt.currency_review%ROWTYPE;
BEGIN
    IF p_actor IS NULL OR p_id IS NULL OR p_proposal IS NULL OR p_approved IS NULL OR
        wlt.valid_currency_evidence(p_evidence) IS DISTINCT FROM true THEN
        RETURN 'invalid';
    END IF;
    -- The review identity is immutable independently of the proposal state.
    SELECT r.* INTO existing FROM wlt.currency_review r WHERE r.id=p_id;
    IF FOUND THEN
        IF ROW(existing.proposal_id,existing.reviewed_by,existing.approved,existing.evidence)
            IS DISTINCT FROM ROW(p_proposal,p_actor,p_approved,p_evidence) THEN
            RETURN 'conflict';
        END IF;
        RETURN 'replayed';
    END IF;
    SELECT p.* INTO proposal FROM wlt.currency_proposal p WHERE p.id=p_proposal;
    IF NOT FOUND THEN RETURN 'unavailable'; END IF;
    IF proposal.proposed_by=p_actor THEN RETURN 'authority'; END IF;
    PERFORM c.id FROM wlt.currency c WHERE c.id=proposal.currency_id FOR NO KEY UPDATE;

    INSERT INTO wlt.currency_review(proposal_id,id,proposed_by,reviewed_by,approved,evidence)
        VALUES(p_proposal,p_id,proposal.proposed_by,p_actor,p_approved,p_evidence)
        ON CONFLICT DO NOTHING;
    IF FOUND THEN RETURN 'committed'; END IF;
    SELECT r.* INTO existing FROM wlt.currency_review r WHERE r.proposal_id=p_proposal;
    IF NOT FOUND OR ROW(existing.id,existing.reviewed_by,existing.approved,existing.evidence)
        IS DISTINCT FROM ROW(p_id,p_actor,p_approved,p_evidence) THEN
        RETURN 'conflict';
    END IF;
    RETURN 'replayed';
END;
$$;
REVOKE ALL ON FUNCTION wlt.review_currency(uuid,uuid,uuid,boolean,text) FROM PUBLIC;

CREATE FUNCTION wlt.activate_currency(p_actor uuid,p_proposal uuid) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    proposal wlt.currency_proposal%ROWTYPE;
    original_actor uuid;
    approval boolean;
    current_version bigint;
BEGIN
    IF p_actor IS NULL OR p_proposal IS NULL THEN RETURN 'invalid'; END IF;
    SELECT p.* INTO proposal FROM wlt.currency_proposal p WHERE p.id=p_proposal;
    IF NOT FOUND THEN RETURN 'unavailable'; END IF;
    IF proposal.proposed_by=p_actor THEN RETURN 'authority'; END IF;
    PERFORM c.id FROM wlt.currency c WHERE c.id=proposal.currency_id FOR NO KEY UPDATE;
    SELECT p.recorded_by INTO original_actor FROM wlt.currency_policy p WHERE p.proposal_id=p_proposal;
    IF FOUND THEN
        IF original_actor<>p_actor THEN RETURN 'conflict'; END IF;
        RETURN 'replayed';
    END IF;
    SELECT r.approved INTO approval FROM wlt.currency_review r WHERE r.proposal_id=p_proposal;
    IF approval IS DISTINCT FROM true THEN RETURN 'review'; END IF;
    SELECT coalesce(max(p.version),0) INTO current_version
        FROM wlt.currency_policy p WHERE p.currency_id=proposal.currency_id;
    IF current_version<>proposal.version-1 THEN RETURN 'stale'; END IF;
    INSERT INTO wlt.currency_policy(currency_id,version,max_minor,admitted,decision_reference,recorded_by,proposal_id,proposed_by)
        VALUES(proposal.currency_id,proposal.version,proposal.max_minor,proposal.admitted,
            proposal.decision_reference,p_actor,proposal.id,proposal.proposed_by);
    RETURN 'committed';
END;
$$;
REVOKE ALL ON FUNCTION wlt.activate_currency(uuid,uuid) FROM PUBLIC;

-- Readback uses the original committed records, not a second decision log,
-- and does not rerun the command. Missing and other-actor results are both
-- unavailable. Current permission to disclose is checked by the WLT caller.
CREATE FUNCTION wlt.read_currency_proposal(p_actor uuid,p_id uuid)
RETURNS TABLE(id uuid,currency_id uuid,expected_version bigint,max_minor bigint,admitted boolean,decision_reference text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT p.id,p.currency_id,p.version-1,p.max_minor,p.admitted,p.decision_reference
    FROM wlt.currency_proposal p WHERE p.id=p_id AND p.proposed_by=p_actor;
$$;
CREATE FUNCTION wlt.read_currency_review(p_actor uuid,p_id uuid)
RETURNS TABLE(id uuid,proposal_id uuid,approved boolean,evidence text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT r.id,r.proposal_id,r.approved,r.evidence
    FROM wlt.currency_review r WHERE r.id=p_id AND r.reviewed_by=p_actor;
$$;
CREATE FUNCTION wlt.read_currency_activation(p_actor uuid,p_proposal uuid)
RETURNS TABLE(code text,currency_id uuid,version bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT c.code,p.currency_id,p.version FROM wlt.currency_policy p
        JOIN wlt.currency c ON c.id=p.currency_id
    WHERE p.proposal_id=p_proposal AND p.recorded_by=p_actor;
$$;
REVOKE ALL ON FUNCTION wlt.read_currency_proposal(uuid,uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION wlt.read_currency_review(uuid,uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION wlt.read_currency_activation(uuid,uuid) FROM PUBLIC;

-- The policy reader needs only the admitted reference contract, not direct
-- access to the decision records or their attribution metadata.
CREATE FUNCTION wlt.resolve_currency(p_currency uuid,p_code text,p_version bigint)
RETURNS TABLE(atomic_scale smallint,max_minor bigint,admitted boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT c.atomic_scale,p.max_minor,p.proposal_id IS NOT NULL AND p.admitted AND NOT EXISTS (
        SELECT 1 FROM wlt.currency_policy newer
        WHERE newer.currency_id=p.currency_id AND newer.version>p.version
    )
    FROM wlt.currency c JOIN wlt.currency_policy p ON p.currency_id=c.id
    WHERE c.id=p_currency AND c.code=p_code AND p.version=p_version;
$$;
REVOKE ALL ON FUNCTION wlt.resolve_currency(uuid,text,bigint) FROM PUBLIC;
COMMIT;
