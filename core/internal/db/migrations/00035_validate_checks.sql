-- +goose NO TRANSACTION
-- +goose Up
-- Each statement commits on its own, so a table lock ends with its statement and a retry repeats only finished work.
-- VALIDATE CONSTRAINT holds SHARE UPDATE EXCLUSIVE, which lets reads and writes go on while it checks the old rows.
ALTER TABLE public.users
    VALIDATE CONSTRAINT users_github_id_positive,
    VALIDATE CONSTRAINT users_login_length,
    VALIDATE CONSTRAINT users_name_length,
    VALIDATE CONSTRAINT users_avatar_url_length;

ALTER TABLE public.sessions
    VALIDATE CONSTRAINT sessions_id_hash_length,
    VALIDATE CONSTRAINT sessions_key_version_positive,
    VALIDATE CONSTRAINT sessions_token_length,
    VALIDATE CONSTRAINT sessions_refresh_length;

ALTER TABLE public.accounts
    VALIDATE CONSTRAINT accounts_github_id_positive,
    VALIDATE CONSTRAINT accounts_login_length,
    VALIDATE CONSTRAINT accounts_avatar_url_length;

ALTER TABLE public.installations
    VALIDATE CONSTRAINT installations_github_id_positive,
    VALIDATE CONSTRAINT installations_permissions_object;

ALTER TABLE public.repositories
    VALIDATE CONSTRAINT repositories_github_id_positive,
    VALIDATE CONSTRAINT repositories_owner_id_positive,
    VALIDATE CONSTRAINT repositories_name_length,
    VALIDATE CONSTRAINT repositories_full_name_length,
    VALIDATE CONSTRAINT repositories_visibility_length,
    VALIDATE CONSTRAINT repositories_branch_length,
    VALIDATE CONSTRAINT repositories_language_length,
    VALIDATE CONSTRAINT repositories_stargazers_nonnegative;

ALTER TABLE public.sync_state
    VALIDATE CONSTRAINT sync_state_error_length,
    VALIDATE CONSTRAINT sync_state_seen_nonnegative;

ALTER TABLE public.webhook_deliveries
    VALIDATE CONSTRAINT webhook_delivery_id_length,
    VALIDATE CONSTRAINT webhook_event_format,
    VALIDATE CONSTRAINT webhook_action_length,
    VALIDATE CONSTRAINT webhook_installation_positive,
    VALIDATE CONSTRAINT webhook_payload_length,
    VALIDATE CONSTRAINT webhook_error_length;

ALTER TABLE public.audit_events
    VALIDATE CONSTRAINT audit_action_format,
    VALIDATE CONSTRAINT audit_target_length,
    VALIDATE CONSTRAINT audit_request_id_length,
    VALIDATE CONSTRAINT audit_metadata_object;

-- A write to a team membership that GitHub answers with 404 names neither the team nor the user, so it gets its own code.
-- The new check allows every older code, so the previous release keeps writing; the old check goes only after the new one is valid.
-- Adding and dropping a check takes an exclusive lock, so each waits at most a second and Migrate tries again.
-- +goose StatementBegin
DO $$
BEGIN
    PERFORM set_config('lock_timeout', '1s', true);
    IF NOT EXISTS (SELECT FROM pg_catalog.pg_constraint
                   WHERE conrelid = 'public.administration_targets'::regclass
                     AND conname = 'administration_targets_result_codes_check') THEN
        ALTER TABLE public.administration_targets ADD CONSTRAINT administration_targets_result_codes_check CHECK (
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
                'self_removal_forbidden', 'team_conflict', 'cancelled',
                'team_or_user_not_found'
            ]::text[]
        ) NOT VALID;
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE public.administration_targets VALIDATE CONSTRAINT administration_targets_result_codes_check;

-- +goose StatementBegin
DO $$
BEGIN
    PERFORM set_config('lock_timeout', '1s', true);
    ALTER TABLE public.administration_targets DROP CONSTRAINT IF EXISTS administration_targets_safe_codes_check;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- Validated checks stay validated; only the result-code check goes back to the list without the neutral code.
-- The restored check skips old rows, so a stored neutral code stays readable after a downgrade.
-- +goose StatementBegin
DO $$
BEGIN
    PERFORM set_config('lock_timeout', '1s', true);
    IF NOT EXISTS (SELECT FROM pg_catalog.pg_constraint
                   WHERE conrelid = 'public.administration_targets'::regclass
                     AND conname = 'administration_targets_safe_codes_check') THEN
        ALTER TABLE public.administration_targets ADD CONSTRAINT administration_targets_safe_codes_check CHECK (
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
        ) NOT VALID;
    END IF;
    ALTER TABLE public.administration_targets DROP CONSTRAINT IF EXISTS administration_targets_result_codes_check;
END;
$$;
-- +goose StatementEnd
