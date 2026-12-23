-- 0002: dev/uat/qa environments, per-environment overrides and
-- per-effective-command approvals.
ALTER TABLE profiles ADD COLUMN env_key TEXT NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN builtin INTEGER NOT NULL DEFAULT 0;
ALTER TABLE profiles ADD COLUMN color   TEXT    NOT NULL DEFAULT 'gray';
-- Backfill keys for profiles created before environments existed.
UPDATE profiles SET env_key = 'env-' || id WHERE env_key = '';
CREATE UNIQUE INDEX profiles_project_env_key ON profiles (project_id, env_key);

ALTER TABLE services ADD COLUMN port_env TEXT;

CREATE TABLE service_overrides (
    profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    service_id INTEGER NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    enabled    INTEGER NOT NULL DEFAULT 1,
    work_dir   TEXT,
    command    TEXT,
    args_json  TEXT,
    port       INTEGER,
    health_url TEXT,
    env_json   TEXT,
    PRIMARY KEY (profile_id, service_id)
);

CREATE TABLE dependency_overrides (
    profile_id    INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    dependency_id INTEGER NOT NULL REFERENCES dependencies(id) ON DELETE CASCADE,
    enabled       INTEGER NOT NULL DEFAULT 1,
    host          TEXT,
    port          INTEGER,
    start_command TEXT,
    PRIMARY KEY (profile_id, dependency_id)
);

-- One row per approved effective command:
-- hash = sha256(workDir NUL command NUL args...).
CREATE TABLE command_approvals (
    kind        TEXT    NOT NULL CHECK (kind IN ('service', 'dependency')),
    target_id   INTEGER NOT NULL,
    hash        TEXT    NOT NULL,
    approved_at TEXT    NOT NULL,
    PRIMARY KEY (kind, target_id, hash)
);
