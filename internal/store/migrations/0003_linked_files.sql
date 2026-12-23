-- 0003: environments read values from linked project files (never copied).
-- linked_files_json: ordered list of project-relative dotenv paths.
-- links_customized: 1 once the user edited the list (auto-linking then leaves it alone).
ALTER TABLE profiles ADD COLUMN linked_files_json TEXT    NOT NULL DEFAULT '[]';
ALTER TABLE profiles ADD COLUMN links_customized  INTEGER NOT NULL DEFAULT 0;
