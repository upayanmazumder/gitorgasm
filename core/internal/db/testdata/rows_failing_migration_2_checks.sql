-- Lists each check of migration 2 that an existing row fails, with the number of such rows.
-- No row means that migration 37 can validate every check. The statement only reads.
-- Run it as the role that runs migrations, in a transaction that first runs SET LOCAL row_security = off.
-- Row security hides rows from the application roles; with it off, such a role gets an error instead of no rows.
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (github_id > 0)) AS a,
        count(*) FILTER (WHERE NOT (char_length(login) BETWEEN 1 AND 255)) AS b,
        count(*) FILTER (WHERE NOT (char_length(name) <= 1024)) AS c,
        count(*) FILTER (WHERE NOT (char_length(avatar_url) <= 2048)) AS d
      FROM public.users) t,
     LATERAL (VALUES ('users_github_id_positive', t.a), ('users_login_length', t.b),
                     ('users_name_length', t.c), ('users_avatar_url_length', t.d)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (octet_length(id_hash) = 32)) AS a,
        count(*) FILTER (WHERE NOT (key_version > 0)) AS b,
        count(*) FILTER (WHERE NOT (octet_length(github_token_sealed) <= 4096)) AS c,
        count(*) FILTER (WHERE NOT (octet_length(github_refresh_sealed) <= 4096)) AS d
      FROM public.sessions) t,
     LATERAL (VALUES ('sessions_id_hash_length', t.a), ('sessions_key_version_positive', t.b),
                     ('sessions_token_length', t.c), ('sessions_refresh_length', t.d)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (github_id > 0)) AS a,
        count(*) FILTER (WHERE NOT (char_length(login) BETWEEN 1 AND 255)) AS b,
        count(*) FILTER (WHERE NOT (char_length(avatar_url) <= 2048)) AS c
      FROM public.accounts) t,
     LATERAL (VALUES ('accounts_github_id_positive', t.a), ('accounts_login_length', t.b),
                     ('accounts_avatar_url_length', t.c)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (github_id > 0)) AS a,
        count(*) FILTER (WHERE NOT (jsonb_typeof(permissions) = 'object' AND pg_column_size(permissions) <= 8192)) AS b
      FROM public.installations) t,
     LATERAL (VALUES ('installations_github_id_positive', t.a),
                     ('installations_permissions_object', t.b)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (github_id > 0)) AS a,
        count(*) FILTER (WHERE NOT (owner_id > 0)) AS b,
        count(*) FILTER (WHERE NOT (char_length(name) BETWEEN 1 AND 255)) AS c,
        count(*) FILTER (WHERE NOT (char_length(full_name) BETWEEN 3 AND 511)) AS d,
        count(*) FILTER (WHERE NOT (char_length(visibility) <= 32)) AS e,
        count(*) FILTER (WHERE NOT (char_length(default_branch) <= 255)) AS g,
        count(*) FILTER (WHERE NOT (char_length(language) <= 255)) AS h,
        count(*) FILTER (WHERE NOT (stargazers >= 0)) AS i
      FROM public.repositories) t,
     LATERAL (VALUES ('repositories_github_id_positive', t.a), ('repositories_owner_id_positive', t.b),
                     ('repositories_name_length', t.c), ('repositories_full_name_length', t.d),
                     ('repositories_visibility_length', t.e), ('repositories_branch_length', t.g),
                     ('repositories_language_length', t.h), ('repositories_stargazers_nonnegative', t.i)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (char_length(last_error) <= 2000)) AS a,
        count(*) FILTER (WHERE NOT (repositories_seen >= 0)) AS b
      FROM public.sync_state) t,
     LATERAL (VALUES ('sync_state_error_length', t.a), ('sync_state_seen_nonnegative', t.b)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (char_length(delivery_id) BETWEEN 1 AND 100)) AS a,
        count(*) FILTER (WHERE NOT (event ~ '^[a-z_]{1,64}$')) AS b,
        count(*) FILTER (WHERE NOT (char_length(action) <= 100)) AS c,
        count(*) FILTER (WHERE NOT (installation_id > 0)) AS d,
        count(*) FILTER (WHERE NOT (octet_length(payload) <= 26214400)) AS e,
        count(*) FILTER (WHERE NOT (char_length(last_error) <= 2000)) AS g
      FROM public.webhook_deliveries) t,
     LATERAL (VALUES ('webhook_delivery_id_length', t.a), ('webhook_event_format', t.b),
                     ('webhook_action_length', t.c), ('webhook_installation_positive', t.d),
                     ('webhook_payload_length', t.e), ('webhook_error_length', t.g)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
UNION ALL
SELECT f.check_name, f.failing_rows
FROM (SELECT
        count(*) FILTER (WHERE NOT (action ~ '^[a-z][a-z_]*(\.[a-z][a-z_]*)+$' AND char_length(action) <= 100)) AS a,
        count(*) FILTER (WHERE NOT (char_length(target) <= 255)) AS b,
        count(*) FILTER (WHERE NOT (char_length(request_id) <= 64)) AS c,
        count(*) FILTER (WHERE NOT (jsonb_typeof(metadata) = 'object' AND pg_column_size(metadata) <= 8192)) AS d
      FROM public.audit_events) t,
     LATERAL (VALUES ('audit_action_format', t.a), ('audit_target_length', t.b),
                     ('audit_request_id_length', t.c), ('audit_metadata_object', t.d)) f(check_name, failing_rows)
WHERE f.failing_rows > 0
ORDER BY 1;
