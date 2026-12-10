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
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -tags integration -c -o "$tmp/integration.test" "$package"
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -tags integration,recovery -c -o "$tmp/recovery.test" "$package"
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
  local name="$1" binary="$2" pattern="$3"
  local envs=()
  d exec -i "$name" sh -c 'cat > /tmp/sambthwani.test && chmod 0555 /tmp/sambthwani.test' < "$tmp/$binary.test"
  if [[ "$service" == dsh ]]; then
    envs=(-e "DSH_TEST_ADMIN_DSN=$(dsn postgres)" -e "DSH_TEST_DSN=$(dsn dsh_runtime)")
  else
    envs=(-e "WLT_TEST_ADMIN_DSN=$(dsn postgres)" -e "WLT_TEST_DSN=$(dsn wlt_reader)" \
      -e "WLT_TEST_PROPOSE_DSN=$(dsn wlt_proposer)" -e "WLT_TEST_REVIEW_DSN=$(dsn wlt_reviewer)" \
      -e "WLT_TEST_ACTIVATE_DSN=$(dsn wlt_activator)")
  fi
  d exec --user 65532:65532 "${envs[@]}" "$name" /tmp/sambthwani.test -test.v -test.count=1 "-test.run=$pattern"
}

start_db "$source_db"
roles "$source_db"
if [[ "$service" == dsh ]]; then
  for migration in services/dsh/migrations/*.sql; do sql "$source_db" -q < "$migration"; done
  sql "$source_db" -q <<'SQL'
GRANT USAGE ON SCHEMA dsh TO dsh_runtime;
GRANT SELECT ON ALL TABLES IN SCHEMA dsh TO dsh_runtime;
GRANT INSERT ON dsh.store,dsh.product,dsh.variant,dsh.offer,dsh.catalogue_operation,dsh.offer_price,
    dsh.inventory_item,dsh.inventory_unit,dsh.stock_location,dsh.inventory_operation,
    dsh.reservation,dsh.stock_effect,dsh.stock_transfer,dsh.stock_transfer_arrival TO dsh_runtime;
GRANT INSERT(store_id,id,item_id,location_id) ON dsh.stock TO dsh_runtime;
GRANT UPDATE(id) ON dsh.store,dsh.inventory_item TO dsh_runtime;
GRANT UPDATE(on_hand,reserved,revision) ON dsh.stock TO dsh_runtime;
GRANT UPDATE(stock_id,remaining_units) ON dsh.reservation TO dsh_runtime;
SQL
  run_tests "$source_db" integration '^Test'
else
  sql "$source_db" -q < services/wlt/migrations/0001_currency_policy.sql
  sql "$source_db" -q -c 'GRANT USAGE ON SCHEMA wlt TO wlt_reader; GRANT SELECT ON ALL TABLES IN SCHEMA wlt TO wlt_reader'
  run_tests "$source_db" integration '^(TestPostgresCurrencyPolicy|TestReferenceValidation)$'
  sql "$source_db" -q < services/wlt/migrations/0002_currency_decisions.sql
  sql "$source_db" -q <<'SQL'
GRANT USAGE ON SCHEMA wlt TO wlt_proposer,wlt_reviewer,wlt_activator;
GRANT SELECT ON ALL TABLES IN SCHEMA wlt TO wlt_reader,wlt_proposer,wlt_reviewer,wlt_activator;
GRANT UPDATE(id) ON wlt.currency TO wlt_proposer,wlt_reviewer,wlt_activator;
GRANT INSERT ON wlt.currency_proposal TO wlt_proposer;
GRANT INSERT ON wlt.currency_review TO wlt_reviewer;
GRANT INSERT ON wlt.currency_policy TO wlt_activator;
SQL
  run_tests "$source_db" integration '^TestCurrencyDecisions$'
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
  run_tests "$restore_db" recovery '^TestRecoveredOutcomes$'
else
  run_tests "$restore_db" recovery '^TestRecoveredCurrencyDecisions$'
fi
echo "$service: PostgreSQL integration and recovery passed"
