#!/usr/bin/env bash
# Operator-only; never called by deploys. See docs/local-development.md.
set -euo pipefail

refuse() { printf 'Reset refused: %s\n' "$*" >&2; exit 1; }
usage() {
  printf '%s\n' 'Usage: bash scripts/reset-development-data.sh --context CONTEXT --confirm "RESET gitorgasm DEVELOPMENT DATA on CONTEXT"'
}
context=''
confirmation=''
while (($#)); do
  case "$1" in
    --context)
      (($# >= 2)) && [[ -z "$context" && -n "$2" ]] || refuse 'missing or duplicate --context'
      context=$2; shift 2 ;;
    --confirm)
      (($# >= 2)) && [[ -z "$confirmation" && -n "$2" ]] || refuse 'missing or duplicate --confirm'
      confirmation=$2; shift 2 ;;
    --help) (($# == 1)) && [[ -z "$context$confirmation" ]] || refuse 'unexpected --help'; usage; exit 0 ;;
    *) refuse 'unknown argument (namespace and database are not configurable)' ;;
  esac
done
[[ "$context" =~ ^[[:alnum:]][[:alnum:].:/@_-]*$ ]] || refuse 'an explicit valid --context is required'
[[ "$confirmation" == "RESET gitorgasm DEVELOPMENT DATA on $context" ]] || refuse 'exact context-bound destructive confirmation is required'
command -v kubectl >/dev/null || refuse 'kubectl is required'
command -v jq >/dev/null || refuse 'jq is required'
kube=(kubectl --context "$context" --namespace gitorgasm --request-timeout=20s)

# List all namespace Pods, not just ready/running Pods or one current ReplicaSet.
deployments=$("${kube[@]}" get deployments api worker --output=json)
jq -e '
  (.items | length == 2) and
  ([.items[].metadata.name] | sort == ["api", "worker"]) and
  all(.items[];
    .metadata.namespace == "gitorgasm" and .spec.replicas == 0 and
    .spec.selector.matchLabels["app.kubernetes.io/name"] == .metadata.name)
' <<<"$deployments" >/dev/null || refuse 'api and worker must both have GitOps desired replicas 0 in gitorgasm'
pods=$("${kube[@]}" get pods --output=json)
jq -e '
  (.items | type == "array") and
  all(.items[]; .metadata.namespace == "gitorgasm") and
  all(.items[];
    (.metadata.labels["app.kubernetes.io/name"] != "api") and
    (.metadata.labels["app.kubernetes.io/name"] != "worker") and
    (.metadata.name | test("^(api|worker)-") | not) and
    (any(.metadata.ownerReferences[]?; .kind == "ReplicaSet" and (.name | test("^(api|worker)-"))) | not))
' <<<"$pods" >/dev/null || refuse 'API/worker Pods still exist (including terminating Pods); keep GitOps maintenance active'

# Password stays inside postgres-0; neither a Secret read nor a host DB connection.
# shellcheck disable=SC2016
"${kube[@]}" exec -i postgres-0 --container postgres -- sh -eu -c '
  [ "${POSTGRES_DB:-}" = gitorgasm ] && [ "${POSTGRES_USER:-}" = gitorgasm ] || {
    echo "Reset refused: unexpected container database identity" >&2; exit 1;
  }
  [ -n "${POSTGRES_PASSWORD:-}" ] || { echo "Reset refused: missing container credential" >&2; exit 1; }
  unset PGOPTIONS PGSERVICE PGSERVICEFILE PGHOSTADDR PGPASSFILE
  export PGPASSWORD="$POSTGRES_PASSWORD" PGHOST=/var/run/postgresql PGPORT=5432
  export PGAPPNAME=gitorgasm-development-reset
  exec psql -X -w --username=gitorgasm --dbname=gitorgasm --set=ON_ERROR_STOP=1 --quiet
' <<'SQL'
BEGIN;
SET LOCAL search_path = pg_catalog;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
DO $reset$
DECLARE
  -- App migrations 1..6; River v0.51.1 main migrations 1..8.
  -- River migration 7 dropped river_client / river_client_queue.
  data_tables constant text[] := ARRAY[
    'accounts', 'administration_operations', 'administration_targets', 'audit_events',
    'contribution_events', 'contribution_run_repositories', 'contribution_runs',
    'installations', 'repositories', 'repository_ingest_state',
    'river_job', 'river_leader', 'river_notification', 'river_queue',
    'score_snapshots', 'scoring_presets', 'scoring_state', 'sessions',
    'staged_contributions', 'sync_state', 'user_installations', 'users', 'webhook_deliveries'
  ];
  metadata_tables constant text[] := ARRAY['goose_db_version', 'river_migration'];
  sequence_names constant text[] := ARRAY[
    'audit_events_id_seq', 'contribution_runs_id_seq', 'goose_db_version_id_seq',
    'river_job_id_seq', 'river_notification_id_seq', 'users_id_seq'
  ];
  all_tables text[] := data_tables || metadata_tables;
  table_sql text;
  actual text[];
BEGIN
  IF current_database() <> 'gitorgasm' OR current_user <> 'gitorgasm'
     OR (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()) <> 'gitorgasm'
     OR pg_is_in_recovery() THEN
    RAISE EXCEPTION 'Reset refused: unexpected database, role, owner, or recovery state';
  END IF;
  IF EXISTS (SELECT FROM pg_stat_activity WHERE datid = (SELECT oid FROM pg_database WHERE datname = current_database())
             AND pid <> pg_backend_pid())
     OR EXISTS (SELECT FROM pg_prepared_xacts WHERE database = current_database()) THEN
    RAISE EXCEPTION 'Reset refused: other database sessions or prepared transactions exist';
  END IF;
  IF EXISTS (SELECT FROM pg_namespace WHERE nspname NOT IN ('public', 'pg_catalog', 'information_schema', 'pg_toast')
             AND nspname !~ '^pg_(toast_)?temp_[0-9]+$') THEN
    RAISE EXCEPTION 'Reset refused: unexpected schema';
  END IF;
  IF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname = 'public'
                 AND pg_get_userbyid(nspowner) IN ('gitorgasm', 'pg_database_owner')) THEN
    RAISE EXCEPTION 'Reset refused: unexpected public schema owner';
  END IF;
  SELECT array_agg(c.relname::text ORDER BY c.relname) INTO actual
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'f');
  IF actual IS DISTINCT FROM (SELECT array_agg(name ORDER BY name) FROM unnest(all_tables) name)
     OR EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                WHERE n.nspname = 'public' AND c.relname = ANY(all_tables)
                AND (c.relkind <> 'r' OR c.relowner <> (SELECT oid FROM pg_roles WHERE rolname = 'gitorgasm'))) THEN
    RAISE EXCEPTION 'Reset refused: unknown, missing, nonordinary, or foreign-owned tables';
  END IF;
  SELECT string_agg(format('public.%I', name), ', ' ORDER BY name) INTO table_sql FROM unnest(all_tables) name;
  EXECUTE 'LOCK TABLE ' || table_sql || ' IN ACCESS EXCLUSIVE MODE';
  IF EXISTS (SELECT FROM pg_inherits WHERE inhrelid IN (SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace)
             OR inhparent IN (SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace))
     OR EXISTS (SELECT FROM pg_trigger WHERE tgrelid IN (SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace)
                AND NOT tgisinternal)
     OR EXISTS (SELECT FROM pg_depend d JOIN pg_class c ON c.oid = d.objid
                WHERE d.classid = 'pg_class'::regclass AND d.deptype = 'e' AND c.relnamespace = 'public'::regnamespace) THEN
    RAISE EXCEPTION 'Reset refused: inheritance, user triggers, or extension-owned relations';
  END IF;
  IF (SELECT array_agg(version_id ORDER BY id) FROM public.goose_db_version) IS DISTINCT FROM ARRAY[0,1,2,3,4,5,6]::bigint[]
     OR EXISTS (SELECT FROM public.goose_db_version WHERE NOT is_applied)
     OR (SELECT array_agg(version ORDER BY version) FROM public.river_migration WHERE line = 'main') IS DISTINCT FROM ARRAY[1,2,3,4,5,6,7,8]::bigint[]
     OR EXISTS (SELECT FROM public.river_migration WHERE line <> 'main') THEN
    RAISE EXCEPTION 'Reset refused: unexpected goose or River migration history; review table policy for this release';
  END IF;
  SELECT array_agg(c.relname::text ORDER BY c.relname) INTO actual
    FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'S';
  IF actual IS DISTINCT FROM sequence_names THEN
    RAISE EXCEPTION 'Reset refused: unknown or missing sequences';
  END IF;
  -- Every sequence must still be owned by its original table.id column.
  IF EXISTS (
    SELECT FROM pg_class s
    WHERE s.relnamespace = 'public'::regnamespace AND s.relkind = 'S'
      AND NOT EXISTS (
        SELECT FROM pg_depend d JOIN pg_class t ON t.oid = d.refobjid
          JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = d.refobjsubid
        WHERE d.classid = 'pg_class'::regclass AND d.objid = s.oid AND d.objsubid = 0
          AND d.refclassid = 'pg_class'::regclass AND d.deptype IN ('a', 'i')
          AND t.relnamespace = 'public'::regnamespace AND a.attname = 'id'
          AND s.relname = t.relname || '_id_seq' AND t.relname = ANY(all_tables))) THEN
    RAISE EXCEPTION 'Reset refused: unexpected sequence ownership';
  END IF;
  -- A retained object must not share a data sequence, even through a default.
  IF EXISTS (
    SELECT FROM pg_depend d JOIN pg_class s ON s.oid = d.refobjid
      LEFT JOIN pg_attrdef a ON d.classid = 'pg_attrdef'::regclass AND a.oid = d.objid
      LEFT JOIN pg_class t ON t.oid = a.adrelid
    WHERE d.refclassid = 'pg_class'::regclass AND s.relnamespace = 'public'::regnamespace
      AND s.relkind = 'S' AND s.relname <> 'goose_db_version_id_seq'
      AND NOT (d.classid = 'pg_attrdef'::regclass AND t.relnamespace = 'public'::regnamespace
               AND t.relname = ANY(data_tables) AND s.relname = t.relname || '_id_seq')) THEN
    RAISE EXCEPTION 'Reset refused: data sequence has an unexpected dependent object';
  END IF;
  -- RESTRICT is deliberate: never cascade into retained metadata or any other table.
  SELECT string_agg(format('public.%I', name), ', ' ORDER BY name) INTO table_sql FROM unnest(data_tables) name;
  EXECUTE 'TRUNCATE TABLE ' || table_sql || ' RESTART IDENTITY RESTRICT';
END
$reset$;
COMMIT;
SQL
printf '%s\n' 'Development data reset committed in gitorgasm only. Keep maintenance active until reviewed GitOps scale-up.'
