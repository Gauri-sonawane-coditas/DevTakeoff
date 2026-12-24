-- 0005: projects scanned from a person's own computer (team mode) remember which folder they came from.
ALTER TABLE projects ADD COLUMN upload_folder TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN uploaded_at   TEXT;
