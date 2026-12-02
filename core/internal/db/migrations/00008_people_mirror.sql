-- +goose Up
-- Directory identities are GitHub IDs, not local authenticated users.
CREATE TABLE teams (
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    github_id BIGINT NOT NULL CHECK (github_id > 0),
    slug TEXT NOT NULL CHECK (char_length(slug) BETWEEN 1 AND 255),
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 255),
    description TEXT,
    privacy TEXT NOT NULL CHECK (privacy IN ('closed', 'secret')),
    PRIMARY KEY (installation_id, github_id),
    UNIQUE (installation_id, slug)
);

CREATE TABLE organization_members (
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    github_user_id BIGINT NOT NULL CHECK (github_user_id > 0),
    login TEXT NOT NULL CHECK (char_length(login) BETWEEN 1 AND 255),
    role TEXT NOT NULL CHECK (role IN ('member', 'admin')),
    PRIMARY KEY (installation_id, github_user_id)
);

CREATE TABLE team_memberships (
    installation_id BIGINT NOT NULL,
    team_id BIGINT NOT NULL,
    github_user_id BIGINT NOT NULL,
    login TEXT NOT NULL CHECK (char_length(login) BETWEEN 1 AND 255),
    role TEXT NOT NULL CHECK (role IN ('member', 'maintainer')),
    PRIMARY KEY (installation_id, team_id, github_user_id),
    FOREIGN KEY (installation_id, team_id)
        REFERENCES teams(installation_id, github_id) ON DELETE CASCADE,
    FOREIGN KEY (installation_id, github_user_id)
        REFERENCES organization_members(installation_id, github_user_id) ON DELETE CASCADE
);
CREATE INDEX team_memberships_user_idx ON team_memberships (installation_id, github_user_id);

CREATE TABLE team_repositories (
    installation_id BIGINT NOT NULL,
    team_id BIGINT NOT NULL,
    repository_id BIGINT NOT NULL,
    PRIMARY KEY (installation_id, team_id, repository_id),
    FOREIGN KEY (installation_id, team_id)
        REFERENCES teams(installation_id, github_id) ON DELETE CASCADE,
    FOREIGN KEY (installation_id, repository_id)
        REFERENCES repositories(installation_id, github_id) ON DELETE CASCADE
);
CREATE INDEX team_repositories_repository_idx ON team_repositories (installation_id, repository_id);

-- Email-only invitations deliberately retain neither an email nor a fabricated login.
CREATE TABLE organization_invitations (
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    github_id BIGINT NOT NULL CHECK (github_id > 0),
    invitee_id BIGINT CHECK (invitee_id > 0),
    invitee_login TEXT CHECK (char_length(invitee_login) BETWEEN 1 AND 255),
    role TEXT NOT NULL CHECK (char_length(role) BETWEEN 1 AND 64),
    invited_at TIMESTAMPTZ NOT NULL,
    team_count INTEGER NOT NULL CHECK (team_count >= 0),
    PRIMARY KEY (installation_id, github_id)
);

CREATE TABLE people_sync_state (
    installation_id BIGINT PRIMARY KEY REFERENCES installations(github_id) ON DELETE CASCADE,
    last_started_at TIMESTAMPTZ,
    last_succeeded_at TIMESTAMPTZ,
    last_finished_at TIMESTAMPTZ,
    -- Runtime supplies classified fixed codes, never upstream error text.
    last_error_code TEXT CHECK (last_error_code ~ '^[a-z][a-z0-9_]{0,63}$'),
    -- SHA-256 of canonical scoring team definitions, memberships and repository restrictions.
    membership_digest TEXT CHECK (membership_digest ~ '^[0-9a-f]{64}$')
);

-- Cursor and its normalized page advance in one transaction; only a full pass publishes.
CREATE TABLE people_sync_runs (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    cursor JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(cursor) = 'object'),
    started_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX people_sync_runs_installation_idx ON people_sync_runs (installation_id, id DESC);

CREATE TABLE people_sync_pages (
    run_id BIGINT NOT NULL REFERENCES people_sync_runs(id) ON DELETE CASCADE,
    resource TEXT NOT NULL CHECK (resource IN (
        'teams', 'members', 'owners', 'team_members', 'team_maintainers',
        'team_repositories', 'invitations'
    )),
    -- Zero denotes a top-level resource; team resources use the stable GitHub team ID.
    parent_id BIGINT NOT NULL DEFAULT 0,
    page_number INTEGER NOT NULL CHECK (page_number > 0),
    -- Only normalized minimal directory records belong here, never raw GitHub responses.
    rows JSONB NOT NULL CHECK (jsonb_typeof(rows) = 'array'),
    PRIMARY KEY (run_id, resource, parent_id, page_number),
    CHECK (
        (resource IN ('teams', 'members', 'owners', 'invitations') AND parent_id = 0)
        OR (resource IN ('team_members', 'team_maintainers', 'team_repositories') AND parent_id > 0)
    )
);

-- +goose Down
DROP TABLE people_sync_pages;
DROP TABLE people_sync_runs;
DROP TABLE people_sync_state;
DROP TABLE organization_invitations;
DROP TABLE team_repositories;
DROP TABLE team_memberships;
DROP TABLE organization_members;
DROP TABLE teams;
