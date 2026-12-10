#!/usr/bin/env bash
# Run the existing owner-native Go/PostgreSQL suites and independent restore.
# Test-only image and credentials; no ports, external network or shared volumes.
set -euo pipefail
cd "$(dirname "$0")/.."
service="${1:-}"
case "$service" in
  dsh) database=sambthwani_inventory_test; package=./internal/inventory ;;
  wlt) database=sambthwani_currency_test; package=./internal/currency ;;
  *) echo "usage: bash scripts/test-postgres.sh dsh|wlt" >&2; exit 2 ;;
esac
image=postgis/postgis@sha256:326600919729c6f894cd5ca224f6db1f82ed239a34f4c6b8849b5dadfc15347a
nonce="$(openssl rand -hex 12)"
source_db="sambthwani-test-$service-$nonce"
restore_db="$source_db-restore"
tmp="$(mktemp -d)"
owned=()
# Do not let Git for Windows rewrite Linux container paths.
d() { MSYS_NO_PATHCONV=1 docker "$@"; }
cleanup() {
  local result=$? name
  trap - EXIT
  for name in "${owned[@]}"; do
    if ! d rm -fv "$name" >/dev/null; then result=1; fi
  done
  rm -rf -- "$tmp"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

d image inspect "$image" >/dev/null 2>&1 || d pull --platform linux/amd64 "$image"
(
  cd "services/$service"
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -tags integration -covermode=atomic -coverpkg=./... -c -o "$tmp/integration.test" "$package"
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -tags integration,recovery -covermode=atomic -coverpkg=./... -c -o "$tmp/recovery.test" "$package"
)
sha256sum "$tmp/"*.test

start_db() {
  local name="$1" i
  admin_pw="$(openssl rand -hex 24)"
  runtime_pw="$(openssl rand -hex 24)"
  d run -d --pull never --platform linux/amd64 --name "$name" --label "com.sambthwani.test=$nonce" \
    --network none --memory 768m --cpus 2 --pids-limit 128 --shm-size 64m \
    --tmpfs /var/lib/postgresql:rw,size=768m \
    -e "POSTGRES_DB=$database" -e "POSTGRES_PASSWORD=$admin_pw" "$image" \
    -c shared_buffers=64MB -c max_connections=40 >/dev/null
  owned+=("$name")
  for i in $(seq 1 60); do
    if d exec "$name" pg_isready -h 127.0.0.1 -U postgres -d "$database" -q; then
      [[ "$(sql "$name" -Atc 'SHOW server_version')" == 18.7 ]]
      return
    fi
    sleep 1
  done
  echo "PostgreSQL readiness timeout" >&2
  return 1
}
sql() {
  local name="$1"; shift
  d exec -i "$name" psql -X -U postgres -d "$database" -v ON_ERROR_STOP=1 "$@"
}
role() {
  local name="$1" principal="$2"
  sql "$name" -q -c "CREATE ROLE $principal LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '$runtime_pw-$principal'"
}
roles() {
  if [[ "$service" == dsh ]]; then
    role "$1" dsh_runtime
  else
    for principal in wlt_reader wlt_proposer wlt_reviewer wlt_activator; do role "$1" "$principal"; done
  fi
}
dsn() {
  local principal="$1" pass
  if [[ "$principal" == postgres ]]; then pass="$admin_pw"; else pass="$runtime_pw-$principal"; fi
  printf 'postgresql://%s:%s@127.0.0.1:5432/%s?sslmode=disable' "$principal" "$pass" "$database"
}
run_tests() {
  local name="$1" binary="$2" pattern="$3" report="$4"
  local envs=()
  d exec -i "$name" sh -c 'cat > /tmp/sambthwani.test && chmod 0555 /tmp/sambthwani.test' < "$tmp/$binary.test"
  if [[ "$service" == dsh ]]; then
    envs=(-e "DSH_TEST_ADMIN_DSN=$(dsn postgres)" -e "DSH_TEST_DSN=$(dsn dsh_runtime)")
  else
    envs=(-e "WLT_TEST_ADMIN_DSN=$(dsn postgres)" -e "WLT_TEST_DSN=$(dsn wlt_reader)" \
      -e "WLT_TEST_PROPOSE_DSN=$(dsn wlt_proposer)" -e "WLT_TEST_REVIEW_DSN=$(dsn wlt_reviewer)" \
      -e "WLT_TEST_ACTIVATE_DSN=$(dsn wlt_activator)")
  fi
  d exec --user 65532:65532 "${envs[@]}" "$name" /tmp/sambthwani.test -test.v -test.count=1 "-test.run=$pattern" "-test.coverprofile=/tmp/$report.out"
  d exec "$name" cat "/tmp/$report.out" > "$tmp/$report.out"
  test -s "$tmp/$report.out"
}

# Exercise the real 0007 -> 0008 upgrade on an independent populated database.
# Legacy fixture rows represent previously committed movements, not new
# product writes. First show an inconsistent historical count fails closed.
upgrade_dsh() {
  local name="$1" db=sambthwani_upgrade_reference migration
  d exec "$name" createdb -U postgres "$db"
  for migration in services/dsh/migrations/000[1-7]_*.sql; do
    d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 < "$migration"
  done
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
INSERT INTO dsh.store(id,owner_person_id,relation)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000002','DIRECT');
INSERT INTO dsh.inventory_item(store_id,id,canonical_unit,increment,quantity_limit)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000003','mg',5,1000);
INSERT INTO dsh.stock_location(store_id,id)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000004');
INSERT INTO dsh.stock(store_id,id,item_id,location_id,on_hand,reserved,revision)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000005',
       '00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000004',105,20,3);
INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000006',
       '00000000-0000-0000-0000-000000000002','receive','{"Intent":{"StockID":"00000000-0000-0000-0000-000000000005","Units":100,"ExpectedRevision":0,"Evidence":"synthetic receipt"},"Unit":"mg","PolicyVersion":1}','committed'),
      ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000007',
       '00000000-0000-0000-0000-000000000002','reserve','{"Demand":{"Lines":[{"LineID":"held","StockID":"00000000-0000-0000-0000-000000000005","Unit":"mg","Quanta":20}],"Totals":[{"StockID":"00000000-0000-0000-0000-000000000005","Unit":"mg","Quanta":20}]},"Policies":[{"StockID":"00000000-0000-0000-0000-000000000005","Version":1}]}','committed');
INSERT INTO dsh.stock_effect(store_id,operation_id,stock_id,operation_kind,on_hand_delta,reserved_delta)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000006',
       '00000000-0000-0000-0000-000000000005','receive',100,0),
      ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000007',
       '00000000-0000-0000-0000-000000000005','reserve',0,20);
INSERT INTO dsh.reservation(store_id,operation_id,line_id,stock_id,original_units,remaining_units)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000007',
       'held','00000000-0000-0000-0000-000000000005',20,20);
GRANT USAGE ON SCHEMA dsh TO dsh_runtime;
GRANT SELECT ON ALL TABLES IN SCHEMA dsh TO dsh_runtime;
GRANT UPDATE(on_hand,reserved,revision) ON dsh.stock TO dsh_runtime;
COMMIT;
SQL
  if d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0008_stock_conservation.sql > "$tmp/upgrade-denial.log" 2>&1; then
    echo 'unattributed legacy quantity was admitted' >&2
    return 1
  fi
  grep -F 'unattributed stock or reservation balance' "$tmp/upgrade-denial.log"
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SELECT on_hand||':'||reserved||':'||revision FROM dsh.stock")" == '105:20:3' ]]
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SELECT to_regprocedure('dsh.project_stock_effect()') IS NULL")" == 't' ]]
  # Remove only the deliberate synthetic corruption in the old test schema.
  # No migration fixes or invents real historical evidence.
  d exec "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    -c 'UPDATE dsh.stock SET on_hand=100'
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-before.sql"
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0008_stock_conservation.sql
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-after.sql"
  diff -u "$tmp/upgrade-before.sql" "$tmp/upgrade-after.sql"
  if d exec "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    -c 'SET ROLE dsh_runtime; UPDATE dsh.stock SET on_hand=101' > "$tmp/legacy-grant-denial.log" 2>&1; then
    echo 'legacy grant bypassed movement projection' >&2
    return 1
  fi
  grep -F 'stock counters change only through an attributed movement' "$tmp/legacy-grant-denial.log"
  echo 'dsh: populated upgrade preserved history and denied unattributed quantity and legacy direct writes'
  # The previous schema permits a committed operation without a movement.
  # Prove the new migration rejects it and preserves the historical rows.
  d exec "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    -c "INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome)
        SELECT store_id,'00000000-0000-0000-0000-000000000008',actor_person_id,'receive',intent,'committed'
        FROM dsh.inventory_operation WHERE id='00000000-0000-0000-0000-000000000006'"
  if d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0009_inventory_operation_integrity.sql > "$tmp/upgrade-operation-denial.log" 2>&1; then
    echo 'incomplete historical operation was admitted' >&2
    return 1
  fi
  grep -F 'inventory operation effects do not match recorded intent' "$tmp/upgrade-operation-denial.log"
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SELECT count(*) FROM dsh.inventory_operation")" == '3' ]]
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SELECT to_regprocedure('dsh.assert_inventory_operation(uuid,uuid)') IS NULL")" == 't' ]]
  # Remove only the deliberate synthetic corruption in the pre-upgrade fixture.
  d exec "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    -c "DELETE FROM dsh.inventory_operation WHERE id='00000000-0000-0000-0000-000000000008'"
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0009_inventory_operation_integrity.sql
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-after.sql"
  diff -u "$tmp/upgrade-before.sql" "$tmp/upgrade-after.sql"
  echo 'dsh: operation closure upgrade preserved history and refused incomplete historical effects'
  # A separate disposable database models a previously inconsistent admission.
  local bad_db=sambthwani_admission_mismatch
  d exec "$name" createdb -U postgres -T "$db" "$bad_db"
  d exec -i "$name" psql -X -U postgres -d "$bad_db" -q -v ON_ERROR_STOP=1 <<'SQL'
INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000008','00000000-0000-0000-0000-000000000002',
'create_item','{"ItemID":"00000000-0000-0000-0000-000000000003","CanonicalUnit":"mg","Increment":10,"Limit":1000,"Units":{}}','committed');
SQL
  if d exec -i "$name" psql -X -U postgres -d "$bad_db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0010_inventory_identity_integrity.sql > "$tmp/upgrade-admission-denial.log" 2>&1; then
    echo 'inconsistent historical admission was accepted' >&2
    return 1
  fi
  grep -F 'inventory identity history differs from recorded admission' "$tmp/upgrade-admission-denial.log"
  [[ "$(d exec "$name" psql -X -U postgres -d "$bad_db" -Atqc \
    "SELECT count(*) FROM dsh.inventory_operation")" == '3' ]]
  # Model a complete historical admission alongside the unrecorded legacy item.
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
INSERT INTO dsh.inventory_item(store_id,id,canonical_unit,increment,quantity_limit)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','mg',5,1000);
INSERT INTO dsh.inventory_unit(store_id,item_id,canonical_unit,unit,numerator,denominator)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','mg','g',1000,1);
INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome)
VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000002',
'create_item','{"ItemID":"00000000-0000-0000-0000-000000000011","CanonicalUnit":"mg","Increment":5,"Limit":1000,"Units":{"g":{"Numerator":1000,"Denominator":1}}}','committed');
COMMIT;
SQL
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-before.sql"
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0010_inventory_identity_integrity.sql
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-after.sql"
  diff -u "$tmp/upgrade-before.sql" "$tmp/upgrade-after.sql"
  echo 'dsh: identity upgrade preserved legacy and attributed identities and refused inconsistent admission'
  # A prior schema accepts malformed definitive reservation intent even
  # though its outcome has no effects. Refuse it without rewriting history.
  local measure_db=sambthwani_measure_mismatch
  d exec "$name" createdb -U postgres -T "$db" "$measure_db"
  d exec "$name" psql -X -U postgres -d "$measure_db" -q -v ON_ERROR_STOP=1 \
    -c "INSERT INTO dsh.inventory_operation(store_id,id,actor_person_id,kind,intent,outcome,reason)
        SELECT store_id,'00000000-0000-0000-0000-000000000013',actor_person_id,'reserve',
               jsonb_set(intent,'{Policies,0,Version}','2'),'rejected','insufficient_stock'
        FROM dsh.inventory_operation WHERE id='00000000-0000-0000-0000-000000000007'"
  d exec "$name" pg_dump -U postgres -d "$measure_db" --schema=dsh --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/measure-before.sql"
  if d exec -i "$name" psql -X -U postgres -d "$measure_db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0011_inventory_measure_integrity.sql > "$tmp/upgrade-measure-denial.log" 2>&1; then
    echo 'inconsistent historical measure was accepted' >&2
    return 1
  fi
  grep -F 'invalid canonical reservation measure or effects' "$tmp/upgrade-measure-denial.log"
  d exec "$name" pg_dump -U postgres -d "$measure_db" --schema=dsh --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/measure-after.sql"
  diff -u "$tmp/measure-before.sql" "$tmp/measure-after.sql"
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0011_inventory_measure_integrity.sql
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-after.sql"
  diff -u "$tmp/upgrade-before.sql" "$tmp/upgrade-after.sql"
  echo 'dsh: canonical measure upgrade preserved history and refused inconsistent definitive intent'
  # Preserve historical attributed and unrecorded Store identities; refuse
  # a formerly permitted invalid name without modifying the old database.
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 <<'SQL'
INSERT INTO dsh.store(id,owner_person_id,relation,display_name,creation_operation_id,creation_actor_id,creation_relation)
VALUES('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000016','MARKETPLACE','Historical Store',
       '00000000-0000-0000-0000-000000000017','00000000-0000-0000-0000-000000000015','MARKETPLACE');
GRANT INSERT ON dsh.store TO dsh_runtime;
SQL
  local store_db=sambthwani_store_mismatch
  d exec "$name" createdb -U postgres -T "$db" "$store_db"
  d exec "$name" psql -X -U postgres -d "$store_db" -q -v ON_ERROR_STOP=1 \
    -c "UPDATE dsh.store SET display_name=U&'\00A0draft' WHERE id='00000000-0000-0000-0000-000000000014'"
  d exec "$name" pg_dump -U postgres -d "$store_db" --schema=dsh --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/store-before.sql"
  if d exec -i "$name" psql -X -U postgres -d "$store_db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0012_store_admission_integrity.sql > "$tmp/upgrade-store-denial.log" 2>&1; then
    echo 'invalid historical Store admission was accepted' >&2
    return 1
  fi
  grep -F 'store_draft_creation_check' "$tmp/upgrade-store-denial.log"
  d exec "$name" pg_dump -U postgres -d "$store_db" --schema=dsh --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/store-after.sql"
  diff -u "$tmp/store-before.sql" "$tmp/store-after.sql"
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-before.sql"
  d exec -i "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    < services/dsh/migrations/0012_store_admission_integrity.sql
  d exec "$name" pg_dump -U postgres -d "$db" --schema=dsh --data-only --inserts \
    --restrict-key=SambthwaniTestRestore > "$tmp/upgrade-after.sql"
  diff -u "$tmp/upgrade-before.sql" "$tmp/upgrade-after.sql"
  if d exec "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    -c "SET ROLE dsh_runtime; INSERT INTO dsh.store(id,owner_person_id,relation) VALUES('00000000-0000-0000-0000-000000000018','00000000-0000-0000-0000-000000000015','DIRECT')" > "$tmp/upgrade-store-legacy-grant.log" 2>&1; then
    echo 'legacy Store grant bypassed native admission' >&2
    return 1
  fi
  grep -F 'Store requires owner admission' "$tmp/upgrade-store-legacy-grant.log"
  d exec "$name" psql -X -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
    -c 'GRANT EXECUTE ON FUNCTION dsh.create_store_draft(uuid,uuid,uuid,text,text) TO dsh_runtime; REVOKE INSERT ON dsh.store FROM dsh_runtime'
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SET ROLE dsh_runtime; SELECT dsh.create_store_draft('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000015','00000000-0000-0000-0000-000000000017','Historical Store','MARKETPLACE')")" == 'authority' ]]
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SET ROLE dsh_runtime; SELECT dsh.create_store_draft('00000000-0000-0000-0000-000000000018','00000000-0000-0000-0000-000000000015','00000000-0000-0000-0000-000000000019','New draft','DIRECT')")" == 'created' ]]
  [[ "$(d exec "$name" psql -X -U postgres -d "$db" -Atqc \
    "SET ROLE dsh_runtime; SELECT dsh.create_store_draft('00000000-0000-0000-0000-000000000018','00000000-0000-0000-0000-000000000015','00000000-0000-0000-0000-000000000019','New draft','DIRECT')")" == 'replayed' ]]
  echo 'dsh: Store upgrade preserved original identities, denied legacy bypass and verified native admission and replay'

}

start_db "$source_db"
roles "$source_db"
if [[ "$service" == dsh ]]; then
  for migration in services/dsh/migrations/*.sql; do sql "$source_db" -q < "$migration"; done
  sql "$source_db" -q <<'SQL'
GRANT USAGE ON SCHEMA dsh TO dsh_runtime;
GRANT SELECT ON ALL TABLES IN SCHEMA dsh TO dsh_runtime;
GRANT EXECUTE ON FUNCTION dsh.create_store_draft(uuid,uuid,uuid,text,text) TO dsh_runtime;
GRANT INSERT ON dsh.product,dsh.variant,dsh.offer,dsh.catalogue_operation,dsh.offer_price,
    dsh.inventory_operation,
    dsh.stock_effect,dsh.stock_transfer,dsh.stock_transfer_arrival TO dsh_runtime;
GRANT UPDATE(id) ON dsh.store,dsh.inventory_item TO dsh_runtime;
GRANT UPDATE(id) ON dsh.stock TO dsh_runtime;
GRANT UPDATE(line_id) ON dsh.reservation TO dsh_runtime;
SQL
  run_tests "$source_db" integration '^Test' postgres-integration
  upgrade_dsh "$source_db"
else
  sql "$source_db" -q < services/wlt/migrations/0001_currency_policy.sql
  sql "$source_db" -q -c 'GRANT USAGE ON SCHEMA wlt TO wlt_reader; GRANT SELECT ON ALL TABLES IN SCHEMA wlt TO wlt_reader'
  run_tests "$source_db" integration '^(TestPostgresCurrencyPolicy|TestReferenceValidation)$' postgres-policy
  sql "$source_db" -q < services/wlt/migrations/0002_currency_decisions.sql
  sql "$source_db" -q <<'SQL'
GRANT USAGE ON SCHEMA wlt TO wlt_proposer,wlt_reviewer,wlt_activator;
GRANT SELECT ON ALL TABLES IN SCHEMA wlt TO wlt_reader,wlt_proposer,wlt_reviewer,wlt_activator;
GRANT UPDATE(id) ON wlt.currency TO wlt_proposer,wlt_reviewer,wlt_activator;
GRANT INSERT ON wlt.currency_proposal TO wlt_proposer;
GRANT INSERT ON wlt.currency_review TO wlt_reviewer;
GRANT INSERT ON wlt.currency_policy TO wlt_activator;
SQL
  run_tests "$source_db" integration '^TestCurrencyDecisions$' postgres-decisions
fi

# PostgreSQL can flatten associative AND trees when parsing its own DDL.
# Canonicalize the source schema with PostgreSQL, not by dropping constraints
# or normalizing arbitrary text. Compare all restored DDL and ACLs exactly.
dump_schema() {
  d exec "$1" pg_dump -U postgres -d "$2" --schema="$service" --schema-only \
    --restrict-key=SambthwaniTestRestore
}
snapshot_data() {
  # Native JSONB encodes each complete row on one line, including generated
  # columns and escaped newlines. Table identity and duplicate rows survive.
  sql "$1" -Atq <<'SQL' | LC_ALL=C sort
SELECT format('SELECT jsonb_build_array(%L,to_jsonb(t))::text FROM %I.%I t',
    schemaname || '.' || tablename, schemaname, tablename)
FROM pg_tables WHERE schemaname IN ('dsh','wlt') ORDER BY schemaname,tablename
\gexec
SQL
}
dump_schema "$source_db" "$database" > "$tmp/source.schema"
d exec "$source_db" createdb -U postgres sambthwani_schema_reference
d exec -i "$source_db" psql -X -U postgres -d sambthwani_schema_reference -q -v ON_ERROR_STOP=1 < "$tmp/source.schema"
dump_schema "$source_db" sambthwani_schema_reference > "$tmp/original.schema"
snapshot_data "$source_db" > "$tmp/original.data"
d exec "$source_db" pg_dump -U postgres -d "$database" -Fc --schema="$service" > "$tmp/backup.dump"
start_db "$restore_db"
roles "$restore_db"
d exec -i "$restore_db" pg_restore -U postgres -d "$database" --exit-on-error < "$tmp/backup.dump"
dump_schema "$restore_db" "$database" > "$tmp/restored.schema"
snapshot_data "$restore_db" > "$tmp/restored.data"
diff -u "$tmp/original.schema" "$tmp/restored.schema"
diff -u "$tmp/original.data" "$tmp/restored.data"
echo "$service: independent database restore matched schema, grants and data"
if [[ "$service" == dsh ]]; then
  run_tests "$restore_db" recovery '^TestRecoveredOutcomes$' postgres-recovery
else
  run_tests "$restore_db" recovery '^TestRecoveredCurrencyDecisions$' postgres-recovery
fi
mkdir -p "services/$service/coverage"
cp "$tmp/"*.out "services/$service/coverage/"
echo "$service: PostgreSQL integration and recovery passed"
