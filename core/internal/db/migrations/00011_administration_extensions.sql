-- +goose Up
-- Resolve the six replaced checks by their actual catalog column sets, not the
-- generated names of migration 5's anonymous multi-column constraints.
-- +goose StatementBegin
DO $$
DECLARE
    old_check RECORD;
    dropped INTEGER := 0;
BEGIN
    FOR old_check IN
        SELECT c.conrelid::regclass AS relation, c.conname
        FROM pg_constraint c
        CROSS JOIN LATERAL (
            SELECT array_agg(a.attname::text ORDER BY a.attname) AS names
            FROM unnest(c.conkey) AS key(attnum)
            JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = key.attnum
        ) columns
        WHERE c.contype = 'c'
          AND (
              (c.conrelid = 'administration_operations'::regclass AND columns.names IN (
                  ARRAY['kind'], ARRAY['status'], ARRAY['kind', 'team_slug'],
                  ARRAY['kind', 'role'], ARRAY['completed_at', 'status']
              ))
              OR (c.conrelid = 'administration_targets'::regclass AND columns.names = ARRAY['code'])
          )
    LOOP
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', old_check.relation, old_check.conname);
        dropped := dropped + 1;
    END LOOP;
    IF dropped <> 6 THEN
        RAISE EXCEPTION 'expected six migration-5 administration checks, found %', dropped;
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE administration_operations
    ADD COLUMN mode TEXT NOT NULL DEFAULT 'execute',
    ADD COLUMN plan_of TEXT REFERENCES administration_operations(id),
    ADD COLUMN plan_expires_at TIMESTAMPTZ,
    ADD COLUMN cancel_requested_at TIMESTAMPTZ,
    ADD COLUMN payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD CONSTRAINT administration_operations_kind_check CHECK (kind IN (
        'invite', 'team_membership', 'organization_role', 'member_removal',
        'team_member_removal', 'invitation_cancellation', 'team_create', 'team_update', 'team_delete'
    )),
    ADD CONSTRAINT administration_operations_status_check CHECK (status IN (
        'queued', 'running', 'planning', 'ready', 'completed', 'interrupted'
    )),
    ADD CONSTRAINT administration_operations_mode_check CHECK (mode IN ('plan', 'execute')),
    ADD CONSTRAINT administration_operations_team_scope_check
        CHECK ((kind IN ('team_membership', 'team_member_removal')) = (team_slug IS NOT NULL)),
    ADD CONSTRAINT administration_operations_role_scope_check
        CHECK ((kind = 'organization_role') = (role IS NOT NULL)),
    ADD CONSTRAINT administration_operations_completion_check
        CHECK ((status IN ('ready', 'completed', 'interrupted')) = (completed_at IS NOT NULL)),
    ADD CONSTRAINT administration_operations_planning_check
        CHECK (status NOT IN ('planning', 'ready') OR mode = 'plan'),
    ADD CONSTRAINT administration_operations_planning_started_check
        CHECK (status <> 'planning' OR started_at IS NOT NULL),
    ADD CONSTRAINT administration_operations_plan_reference_check
        CHECK (plan_of IS NULL OR (mode = 'execute' AND plan_of <> id)),
    ADD CONSTRAINT administration_operations_plan_expiry_check
        CHECK ((mode = 'plan' OR plan_expires_at IS NULL)
            AND (status <> 'ready' OR plan_expires_at IS NOT NULL)),
    ADD CONSTRAINT administration_operations_payload_check
        CHECK (jsonb_typeof(payload) = 'object' AND octet_length(payload::text) <= 4096);

CREATE INDEX administration_operations_plan_of_idx ON administration_operations (plan_of)
    WHERE plan_of IS NOT NULL;

ALTER TABLE administration_targets
    ALTER COLUMN login DROP NOT NULL,
    ADD COLUMN target_kind TEXT NOT NULL DEFAULT 'login',
    ADD COLUMN target_ref TEXT,
    ADD COLUMN predicted_status TEXT,
    ADD COLUMN predicted_code TEXT,
    ADD COLUMN result_id BIGINT CHECK (result_id > 0),
    ADD COLUMN result_slug TEXT CHECK (result_slug ~ '^[a-z0-9][a-z0-9_-]{0,99}$');

UPDATE administration_targets SET target_ref = lower(login);

-- Expansion-only: the preceding release inserts login without target_ref. Keep
-- that nullable case and the old login index until every writer supplies refs.
ALTER TABLE administration_targets
    ADD CONSTRAINT administration_targets_kind_check CHECK (target_kind IN ('login', 'invitation', 'team')),
    ADD CONSTRAINT administration_targets_reference_check CHECK (
        (target_kind = 'login' AND login IS NOT NULL
            AND (target_ref IS NULL OR target_ref = lower(login)))
        OR (target_kind = 'invitation' AND login IS NULL AND target_ref IS NOT NULL
            AND target_ref ~ '^[1-9][0-9]{0,18}$'
            AND (length(target_ref) < 19 OR target_ref <= '9223372036854775807'))
        OR (target_kind = 'team' AND login IS NULL AND target_ref IS NOT NULL
            AND char_length(target_ref) BETWEEN 1 AND 100
            AND target_ref = btrim(target_ref) AND target_ref !~ '[[:cntrl:]]')
    ),
    ADD CONSTRAINT administration_targets_reference_key UNIQUE (operation_id, target_kind, target_ref),
    ADD CONSTRAINT administration_targets_prediction_check CHECK (
        (predicted_status IS NULL AND predicted_code IS NULL)
        OR (predicted_status IS NOT NULL AND predicted_code IS NOT NULL
            AND predicted_status IN ('succeeded', 'invited', 'unchanged', 'failed', 'unknown', 'not_attempted'))
    ),
    ADD CONSTRAINT administration_targets_prediction_unknown_check
        CHECK (predicted_status <> 'unknown' OR predicted_code IN ('outcome_unknown', 'membership_changed')),
    ADD CONSTRAINT administration_targets_safe_codes_check CHECK (
        array_remove(ARRAY[code, predicted_code], NULL) <@ ARRAY[
            'role_changed', 'invitation_sent', 'team_member_added', 'team_invitation_sent',
            'already_member', 'already_invited', 'already_team_member', 'role_unchanged',
            'active_member_required', 'self_demotion_forbidden', 'user_not_found', 'not_a_user',
            'team_not_found', 'github_reauthentication_required', 'not_owner',
            'members_permission_required', 'unsupported_account', 'installation_suspended',
            'github_rate_limited', 'github_unavailable',
            'github_forbidden', 'github_invalid', 'outcome_unknown', 'membership_changed', 'interrupted',
            'session_expired', 'organization_not_found',
            'member_removed', 'team_member_removed', 'invitation_cancelled',
            'team_created', 'team_updated', 'team_deleted',
            'not_member', 'not_team_member', 'invitation_absent', 'team_unchanged',
            'self_removal_forbidden', 'team_conflict', 'cancelled'
        ]::text[]
    );

-- Older audit events remain unscoped: no organization is inferred from target.
ALTER TABLE audit_events ADD COLUMN installation_id BIGINT REFERENCES installations(github_id) ON DELETE SET NULL;
CREATE INDEX audit_events_installation_history_idx
    ON audit_events (installation_id, occurred_at DESC, id DESC);

-- +goose Down
-- Restored migration-5 checks intentionally reject extension-only receipts rather
-- than deleting or rewriting durable history to make a downgrade succeed.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM administration_operations WHERE mode = 'plan' OR plan_of IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'cannot downgrade administration plan receipts without losing their meaning';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP INDEX audit_events_installation_history_idx;
ALTER TABLE audit_events DROP COLUMN installation_id;

ALTER TABLE administration_targets
    DROP CONSTRAINT administration_targets_kind_check,
    DROP CONSTRAINT administration_targets_reference_check,
    DROP CONSTRAINT administration_targets_reference_key,
    DROP CONSTRAINT administration_targets_prediction_check,
    DROP CONSTRAINT administration_targets_prediction_unknown_check,
    DROP CONSTRAINT administration_targets_safe_codes_check,
    ALTER COLUMN login SET NOT NULL,
    ADD CONSTRAINT administration_targets_code_check CHECK (code IN (
        'role_changed', 'invitation_sent', 'team_member_added', 'team_invitation_sent',
        'already_member', 'already_invited', 'already_team_member', 'role_unchanged',
        'active_member_required', 'self_demotion_forbidden', 'user_not_found', 'not_a_user',
        'team_not_found', 'github_reauthentication_required', 'not_owner',
        'members_permission_required', 'unsupported_account', 'installation_suspended',
        'github_rate_limited', 'github_unavailable',
        'github_forbidden', 'github_invalid', 'outcome_unknown', 'membership_changed', 'interrupted',
        'session_expired', 'organization_not_found'
    )),
    DROP COLUMN target_kind,
    DROP COLUMN target_ref,
    DROP COLUMN predicted_status,
    DROP COLUMN predicted_code,
    DROP COLUMN result_id,
    DROP COLUMN result_slug;

DROP INDEX administration_operations_plan_of_idx;
ALTER TABLE administration_operations
    DROP CONSTRAINT administration_operations_kind_check,
    DROP CONSTRAINT administration_operations_status_check,
    DROP CONSTRAINT administration_operations_mode_check,
    DROP CONSTRAINT administration_operations_team_scope_check,
    DROP CONSTRAINT administration_operations_role_scope_check,
    DROP CONSTRAINT administration_operations_completion_check,
    DROP CONSTRAINT administration_operations_planning_check,
    DROP CONSTRAINT administration_operations_planning_started_check,
    DROP CONSTRAINT administration_operations_plan_reference_check,
    DROP CONSTRAINT administration_operations_plan_expiry_check,
    DROP CONSTRAINT administration_operations_payload_check,
    ADD CONSTRAINT administration_operations_kind_check CHECK (kind IN ('invite', 'team_membership', 'organization_role')),
    ADD CONSTRAINT administration_operations_status_check CHECK (status IN ('queued', 'running', 'completed', 'interrupted')),
    ADD CONSTRAINT administration_operations_team_scope_check CHECK ((kind = 'team_membership') = (team_slug IS NOT NULL)),
    ADD CONSTRAINT administration_operations_role_scope_check CHECK ((kind = 'organization_role') = (role IS NOT NULL)),
    ADD CONSTRAINT administration_operations_completion_check
        CHECK ((status IN ('completed', 'interrupted')) = (completed_at IS NOT NULL)),
    DROP COLUMN mode,
    DROP COLUMN plan_of,
    DROP COLUMN plan_expires_at,
    DROP COLUMN cancel_requested_at,
    DROP COLUMN payload;
