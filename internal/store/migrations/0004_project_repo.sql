-- 0004: projects cloned from git (team mode) remember their source. No credentials are ever stored.
ALTER TABLE projects ADD COLUMN repo_url  TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN repo_ref  TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN synced_at TEXT;
