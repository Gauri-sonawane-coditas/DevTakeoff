-- 0001: projects, discovered variable metadata, profiles, services, dependencies, settings.
CREATE TABLE projects (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    name              TEXT    NOT NULL,
    path              TEXT    NOT NULL UNIQUE,
    created_at        TEXT    NOT NULL,
    analyzed_at       TEXT,
    stale             INTEGER NOT NULL DEFAULT 0,
    stack_json        TEXT    NOT NULL DEFAULT '[]',
    analysis_json     TEXT    NOT NULL DEFAULT '{}',
    active_profile_id INTEGER
);

CREATE TABLE variables (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    required   TEXT    NOT NULL DEFAULT 'unknown',
    secret     INTEGER,
    UNIQUE (project_id, name)
);

CREATE TABLE profiles (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    description TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL,
    UNIQUE (project_id, name)
);

CREATE TABLE profile_variables (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id   INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    value_sealed TEXT    NOT NULL,
    secret       INTEGER NOT NULL DEFAULT 0,
    updated_at   TEXT    NOT NULL,
    UNIQUE (profile_id, name)
);

CREATE TABLE services (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id      INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT    NOT NULL,
    work_dir        TEXT    NOT NULL DEFAULT '.',
    command         TEXT    NOT NULL DEFAULT '',
    args_json       TEXT    NOT NULL DEFAULT '[]',
    port            INTEGER,
    health_url      TEXT,
    depends_on_json TEXT    NOT NULL DEFAULT '[]',
    auto_detected   INTEGER NOT NULL DEFAULT 0,
    entry_point     TEXT,
    env_json        TEXT    NOT NULL DEFAULT '{}',
    UNIQUE (project_id, name)
);

CREATE TABLE dependencies (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id    INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name          TEXT    NOT NULL,
    kind          TEXT    NOT NULL DEFAULT 'custom',
    host          TEXT    NOT NULL DEFAULT '127.0.0.1',
    port          INTEGER NOT NULL DEFAULT 0,
    start_command TEXT,
    status        TEXT    NOT NULL DEFAULT 'unknown',
    checked_at    TEXT,
    error         TEXT,
    UNIQUE (project_id, name)
);

CREATE TABLE settings (
    project_id           INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    shutdown_timeout_sec INTEGER NOT NULL,
    start_order          TEXT    NOT NULL,
    health_timeout_sec   INTEGER NOT NULL,
    auto_restart         INTEGER NOT NULL DEFAULT 0,
    watch_files          INTEGER NOT NULL DEFAULT 1
);
