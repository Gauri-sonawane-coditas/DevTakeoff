package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// SQLite implements Store.
type SQLite struct {
	db *sql.DB
}

var _ Store = (*SQLite)(nil)

// Open opens (creating if needed) the database at path and applies pending
// migrations. The parent directory is created with 0700 permissions.
func Open(ctx context.Context, path string) (*SQLite, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1) // serialize writers; SQLite is single-writer anyway
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	s := &SQLite{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		db.Close()
		return nil, fmt.Errorf("restrict db permissions: %w", err)
	}
	return s, nil
}

// Close closes the database.
func (s *SQLite) Close() error { return s.db.Close() }

func (s *SQLite) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		name := e.Name()
		verStr, _, ok := strings.Cut(name, "_")
		ver, err := strconv.Atoi(verStr)
		if !ok || err != nil {
			return fmt.Errorf("migration %s: name must start with a number", name)
		}
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, ver).Scan(&n); err != nil {
			return fmt.Errorf("check migration %d: %w", ver, err)
		}
		if n > 0 {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`, ver, name, now()); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

// ---- helpers ---------------------------------------------------------------

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func parseTimePtr(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := parseTime(ns.String)
	return &t
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

func nullStr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func nullInt(i *int) any {
	if i == nil {
		return nil
	}
	return *i
}

func strPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func intPtr(ni sql.NullInt64) *int {
	if !ni.Valid {
		return nil
	}
	v := int(ni.Int64)
	return &v
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func notFound(err error, entity string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NotFound(entity)
	}
	return err
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func conflict(err error, msg string) error {
	if isUnique(err) {
		return domain.NewError(domain.ErrConflict, "ALREADY_EXISTS", msg, "")
	}
	return err
}

// ---- projects --------------------------------------------------------------

const projectCols = `id, name, path, created_at, analyzed_at, stale, stack_json, active_profile_id, repo_url, repo_ref, synced_at, upload_folder, uploaded_at`

type scanner interface{ Scan(dest ...any) error }

func scanProject(r scanner) (domain.Project, error) {
	var p domain.Project
	var created string
	var analyzed sql.NullString
	var stack string
	var active sql.NullInt64
	var repoURL, repoRef string
	var synced, uploadedAt sql.NullString
	var uploadFolder string
	if err := r.Scan(&p.ID, &p.Name, &p.Path, &created, &analyzed, &p.Stale, &stack, &active, &repoURL, &repoRef, &synced, &uploadFolder, &uploadedAt); err != nil {
		return p, err
	}
	if repoURL != "" {
		p.Repo = &domain.RepoInfo{URL: repoURL, Ref: repoRef}
		if t := parseTimePtr(synced); t != nil {
			p.Repo.SyncedAt = *t
		}
	}
	if uploadFolder != "" {
		p.Upload = &domain.UploadInfo{Folder: uploadFolder}
		if t := parseTimePtr(uploadedAt); t != nil {
			p.Upload.ScannedAt = *t
		}
	}
	p.CreatedAt = parseTime(created)
	p.AnalyzedAt = parseTimePtr(analyzed)
	p.Stack = []domain.StackItem{}
	_ = json.Unmarshal([]byte(stack), &p.Stack)
	if active.Valid {
		v := active.Int64
		p.ActiveProfileID = &v
	}
	return p, nil
}

// CreateProject inserts p and sets its ID.
func (s *SQLite) CreateProject(ctx context.Context, p *domain.Project) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	repoURL, repoRef, synced := repoCols(p.Repo)
	upFolder, upAt := uploadCols(p.Upload)
	res, err := s.db.ExecContext(ctx, `INSERT INTO projects(name, path, created_at, stack_json, repo_url, repo_ref, synced_at, upload_folder, uploaded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Path, fmtTime(p.CreatedAt), mustJSON(nonNilStack(p.Stack)), repoURL, repoRef, synced, upFolder, upAt)
	if err != nil {
		return conflict(err, "a project with this path is already imported")
	}
	p.ID, err = res.LastInsertId()
	return err
}

func nonNilStack(s []domain.StackItem) []domain.StackItem {
	if s == nil {
		return []domain.StackItem{}
	}
	return s
}

// GetProject returns a project by ID.
func (s *SQLite) GetProject(ctx context.Context, id int64) (domain.Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE id = ?`, id))
	return p, notFound(err, "project")
}

// GetProjectByPath returns a project by its path.
func (s *SQLite) GetProjectByPath(ctx context.Context, path string) (domain.Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE path = ?`, path))
	return p, notFound(err, "project")
}

// ListProjects returns all projects ordered by name.
func (s *SQLite) ListProjects(ctx context.Context) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectCols+` FROM projects ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdateProject updates mutable project fields.
func (s *SQLite) UpdateProject(ctx context.Context, p domain.Project) error {
	var active any
	if p.ActiveProfileID != nil {
		active = *p.ActiveProfileID
	}
	repoURL, repoRef, synced := repoCols(p.Repo)
	upFolder, upAt := uploadCols(p.Upload)
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET name = ?, analyzed_at = ?, stale = ?, stack_json = ?, active_profile_id = ?, repo_url = ?, repo_ref = ?, synced_at = ?, upload_folder = ?, uploaded_at = ? WHERE id = ?`,
		p.Name, nullTime(p.AnalyzedAt), b2i(p.Stale), mustJSON(nonNilStack(p.Stack)), active, repoURL, repoRef, synced, upFolder, upAt, p.ID)
	return affected(res, err, "project")
}

// repoCols flattens RepoInfo into its columns (empty URL = not a clone).
func repoCols(r *domain.RepoInfo) (url, ref string, synced any) {
	if r == nil {
		return "", "", nil
	}
	if r.SyncedAt.IsZero() {
		return r.URL, r.Ref, nil
	}
	return r.URL, r.Ref, fmtTime(r.SyncedAt)
}

// uploadCols flattens UploadInfo into its columns (empty folder = not a local scan).
func uploadCols(u *domain.UploadInfo) (folder string, at any) {
	if u == nil {
		return "", nil
	}
	if u.ScannedAt.IsZero() {
		return u.Folder, nil
	}
	return u.Folder, fmtTime(u.ScannedAt)
}

func affected(res sql.Result, err error, entity string) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NotFound(entity)
	}
	return nil
}

// DeleteProject removes a project and (via cascades) all its metadata.
func (s *SQLite) DeleteProject(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM command_approvals WHERE kind = 'service' AND target_id IN (SELECT id FROM services WHERE project_id = ?)`,
		`DELETE FROM command_approvals WHERE kind = 'dependency' AND target_id IN (SELECT id FROM dependencies WHERE project_id = ?)`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	if err := affected(res, err, "project"); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveAnalysis stores the latest analysis, stack and analyzedAt; clears stale.
func (s *SQLite) SaveAnalysis(ctx context.Context, projectID int64, a *domain.Analysis, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET analysis_json = ?, stack_json = ?, analyzed_at = ?, stale = 0 WHERE id = ?`,
		mustJSON(a), mustJSON(nonNilStack(a.Stack)), fmtTime(at), projectID)
	return affected(res, err, "project")
}

// GetAnalysis returns the stored analysis (empty if never analyzed).
func (s *SQLite) GetAnalysis(ctx context.Context, projectID int64) (*domain.Analysis, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT analysis_json FROM projects WHERE id = ?`, projectID).Scan(&raw); err != nil {
		return nil, notFound(err, "project")
	}
	a := &domain.Analysis{}
	if err := json.Unmarshal([]byte(raw), a); err != nil {
		return nil, fmt.Errorf("decode analysis: %w", err)
	}
	return a, nil
}

// SetStale marks a project's analysis as (not) stale.
func (s *SQLite) SetStale(ctx context.Context, projectID int64, stale bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET stale = ? WHERE id = ?`, b2i(stale), projectID)
	return affected(res, err, "project")
}

// ---- variables -------------------------------------------------------------

// ListVariableMeta returns user flags keyed by variable name.
func (s *SQLite) ListVariableMeta(ctx context.Context, projectID int64) (map[string]domain.VariableMeta, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, required, secret FROM variables WHERE project_id = ?`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]domain.VariableMeta{}
	for rows.Next() {
		m := domain.VariableMeta{ProjectID: projectID}
		var secret sql.NullInt64
		if err := rows.Scan(&m.ID, &m.Name, &m.Required, &secret); err != nil {
			return nil, err
		}
		if secret.Valid {
			b := secret.Int64 == 1
			m.Secret = &b
		}
		out[m.Name] = m
	}
	return out, rows.Err()
}

// EnsureVariables creates metadata rows (with defaults) for new names.
func (s *SQLite) EnsureVariables(ctx context.Context, projectID int64, names []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, n := range names {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO variables(project_id, name) VALUES (?, ?)`, projectID, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveVariableMeta upserts the flags of a variable.
func (s *SQLite) SaveVariableMeta(ctx context.Context, m domain.VariableMeta) (domain.VariableMeta, error) {
	var secret any
	if m.Secret != nil {
		secret = b2i(*m.Secret)
	}
	if m.Required == "" {
		m.Required = domain.RequiredUnknown
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO variables(project_id, name, required, secret) VALUES (?, ?, ?, ?)
		ON CONFLICT(project_id, name) DO UPDATE SET required = excluded.required, secret = excluded.secret`,
		m.ProjectID, m.Name, m.Required, secret)
	if err != nil {
		return m, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT id FROM variables WHERE project_id = ? AND name = ?`, m.ProjectID, m.Name).Scan(&m.ID)
	return m, err
}

// ---- profiles --------------------------------------------------------------

const profileSelect = `SELECT p.id, p.project_id, p.name, p.description, p.created_at, p.env_key, p.builtin, p.color,
	p.linked_files_json, p.links_customized,
	(SELECT COUNT(*) FROM profile_variables v WHERE v.profile_id = p.id) FROM profiles p`

func scanProfile(r scanner) (domain.Profile, error) {
	var p domain.Profile
	var created, linked string
	err := r.Scan(&p.ID, &p.ProjectID, &p.Name, &p.Description, &created, &p.EnvKey, &p.Builtin, &p.Color, &linked, &p.LinksCustomized, &p.VariableCount)
	p.CreatedAt = parseTime(created)
	p.LinkedFiles = []string{}
	_ = json.Unmarshal([]byte(linked), &p.LinkedFiles)
	if p.LinkedFiles == nil {
		p.LinkedFiles = []string{}
	}
	p.LocalCount = p.VariableCount
	p.LinkedCount = len(p.LinkedFiles)
	return p, err
}

// ListProfiles returns a project's environments (builtins first in dev/uat/qa order).
func (s *SQLite) ListProfiles(ctx context.Context, projectID int64) ([]domain.Profile, error) {
	rows, err := s.db.QueryContext(ctx, profileSelect+` WHERE p.project_id = ?
		ORDER BY p.builtin DESC, CASE p.env_key WHEN 'dev' THEN 0 WHEN 'uat' THEN 1 WHEN 'qa' THEN 2 ELSE 3 END, p.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Profile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProfile returns an environment by ID.
func (s *SQLite) GetProfile(ctx context.Context, id int64) (domain.Profile, error) {
	p, err := scanProfile(s.db.QueryRowContext(ctx, profileSelect+` WHERE p.id = ?`, id))
	return p, notFound(err, "environment")
}

// CreateProfile inserts an environment.
func (s *SQLite) CreateProfile(ctx context.Context, p *domain.Profile) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO profiles(project_id, name, description, created_at, env_key, builtin, color, linked_files_json, links_customized) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ProjectID, p.Name, p.Description, fmtTime(p.CreatedAt), p.EnvKey, b2i(p.Builtin), p.Color, mustJSON(nonNil(p.LinkedFiles)), b2i(p.LinksCustomized))
	if err != nil {
		return conflict(err, "an environment with this name or key already exists")
	}
	p.ID, err = res.LastInsertId()
	return err
}

// UpdateProfile updates name, description, envKey, color and linked files.
func (s *SQLite) UpdateProfile(ctx context.Context, p domain.Profile) error {
	res, err := s.db.ExecContext(ctx, `UPDATE profiles SET name = ?, description = ?, env_key = ?, color = ?, linked_files_json = ?, links_customized = ? WHERE id = ?`,
		p.Name, p.Description, p.EnvKey, p.Color, mustJSON(nonNil(p.LinkedFiles)), b2i(p.LinksCustomized), p.ID)
	if isUnique(err) {
		return conflict(err, "an environment with this name or key already exists")
	}
	return affected(res, err, "environment")
}

// DeleteProfile removes an environment and its values/overrides.
func (s *SQLite) DeleteProfile(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profiles WHERE id = ?`, id)
	return affected(res, err, "environment")
}

func scanProfileVar(r scanner) (domain.StoredProfileVariable, error) {
	var v domain.StoredProfileVariable
	var updated string
	err := r.Scan(&v.ID, &v.ProfileID, &v.Name, &v.SealedValue, &v.Secret, &updated)
	v.UpdatedAt = parseTime(updated)
	return v, err
}

// ListProfileVars returns the sealed values of an environment.
func (s *SQLite) ListProfileVars(ctx context.Context, profileID int64) ([]domain.StoredProfileVariable, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, profile_id, name, value_sealed, secret, updated_at FROM profile_variables WHERE profile_id = ? ORDER BY name`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.StoredProfileVariable{}
	for rows.Next() {
		v, err := scanProfileVar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetProfileVar returns one sealed value.
func (s *SQLite) GetProfileVar(ctx context.Context, profileID int64, name string) (domain.StoredProfileVariable, error) {
	v, err := scanProfileVar(s.db.QueryRowContext(ctx, `SELECT id, profile_id, name, value_sealed, secret, updated_at FROM profile_variables WHERE profile_id = ? AND name = ?`, profileID, name))
	return v, notFound(err, "variable")
}

// UpsertProfileVar inserts or replaces a value.
func (s *SQLite) UpsertProfileVar(ctx context.Context, v *domain.StoredProfileVariable) error {
	v.UpdatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO profile_variables(profile_id, name, value_sealed, secret, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(profile_id, name) DO UPDATE SET value_sealed = excluded.value_sealed, secret = excluded.secret, updated_at = excluded.updated_at`,
		v.ProfileID, v.Name, v.SealedValue, b2i(v.Secret), fmtTime(v.UpdatedAt))
	if err != nil {
		return err
	}
	return s.db.QueryRowContext(ctx, `SELECT id FROM profile_variables WHERE profile_id = ? AND name = ?`, v.ProfileID, v.Name).Scan(&v.ID)
}

// DeleteProfileVar removes a value.
func (s *SQLite) DeleteProfileVar(ctx context.Context, profileID int64, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profile_variables WHERE profile_id = ? AND name = ?`, profileID, name)
	return affected(res, err, "variable")
}

// ---- services --------------------------------------------------------------

const serviceCols = `id, project_id, name, work_dir, command, args_json, port, port_env, health_url, depends_on_json, auto_detected, entry_point, env_json`

func scanService(r scanner) (domain.Service, error) {
	var sv domain.Service
	var args, depends, env string
	var port sql.NullInt64
	var portEnv, health, entry sql.NullString
	if err := r.Scan(&sv.ID, &sv.ProjectID, &sv.Name, &sv.WorkDir, &sv.Command, &args, &port, &portEnv, &health, &depends, &sv.AutoDetected, &entry, &env); err != nil {
		return sv, err
	}
	sv.Args, sv.DependsOn, sv.Env = []string{}, []string{}, map[string]string{}
	_ = json.Unmarshal([]byte(args), &sv.Args)
	_ = json.Unmarshal([]byte(depends), &sv.DependsOn)
	_ = json.Unmarshal([]byte(env), &sv.Env)
	if sv.Args == nil {
		sv.Args = []string{}
	}
	if sv.DependsOn == nil {
		sv.DependsOn = []string{}
	}
	if sv.Env == nil {
		sv.Env = map[string]string{}
	}
	sv.Port, sv.PortEnv, sv.HealthURL, sv.EntryPoint = intPtr(port), strPtr(portEnv), strPtr(health), strPtr(entry)
	sv.Runtime = domain.ServiceRuntime{Status: domain.RunStopped}
	return sv, nil
}

func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// ListServices returns a project's services ordered by name.
func (s *SQLite) ListServices(ctx context.Context, projectID int64) ([]domain.Service, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+serviceCols+` FROM services WHERE project_id = ? ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Service{}
	for rows.Next() {
		sv, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, rows.Err()
}

// GetService returns a service by ID.
func (s *SQLite) GetService(ctx context.Context, id int64) (domain.Service, error) {
	sv, err := scanService(s.db.QueryRowContext(ctx, `SELECT `+serviceCols+` FROM services WHERE id = ?`, id))
	return sv, notFound(err, "service")
}

// CreateService inserts a service.
func (s *SQLite) CreateService(ctx context.Context, sv *domain.Service) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO services(project_id, name, work_dir, command, args_json, port, port_env, health_url, depends_on_json, auto_detected, entry_point, env_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sv.ProjectID, sv.Name, sv.WorkDir, sv.Command, mustJSON(nonNil(sv.Args)), nullInt(sv.Port), nullStr(sv.PortEnv), nullStr(sv.HealthURL),
		mustJSON(nonNil(sv.DependsOn)), b2i(sv.AutoDetected), nullStr(sv.EntryPoint), mustJSON(nonNilMap(sv.Env)))
	if err != nil {
		return conflict(err, fmt.Sprintf("a service named %q already exists", sv.Name))
	}
	sv.ID, err = res.LastInsertId()
	return err
}

// UpdateService updates a service.
func (s *SQLite) UpdateService(ctx context.Context, sv domain.Service) error {
	res, err := s.db.ExecContext(ctx, `UPDATE services SET name = ?, work_dir = ?, command = ?, args_json = ?, port = ?, port_env = ?, health_url = ?,
		depends_on_json = ?, auto_detected = ?, entry_point = ?, env_json = ? WHERE id = ?`,
		sv.Name, sv.WorkDir, sv.Command, mustJSON(nonNil(sv.Args)), nullInt(sv.Port), nullStr(sv.PortEnv), nullStr(sv.HealthURL),
		mustJSON(nonNil(sv.DependsOn)), b2i(sv.AutoDetected), nullStr(sv.EntryPoint), mustJSON(nonNilMap(sv.Env)), sv.ID)
	if isUnique(err) {
		return conflict(err, fmt.Sprintf("a service named %q already exists", sv.Name))
	}
	return affected(res, err, "service")
}

// DeleteService removes a service, its overrides and approvals.
func (s *SQLite) DeleteService(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM command_approvals WHERE kind = 'service' AND target_id = ?`, id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM services WHERE id = ?`, id)
	return affected(res, err, "service")
}

// ---- dependencies ----------------------------------------------------------

const depCols = `id, project_id, name, kind, host, port, start_command, status, checked_at, error`

func scanDep(r scanner) (domain.Dependency, error) {
	var d domain.Dependency
	var cmd, checked, errStr sql.NullString
	if err := r.Scan(&d.ID, &d.ProjectID, &d.Name, &d.Kind, &d.Host, &d.Port, &cmd, &d.Status, &checked, &errStr); err != nil {
		return d, err
	}
	d.StartCommand, d.CheckedAt, d.Error = strPtr(cmd), parseTimePtr(checked), strPtr(errStr)
	return d, nil
}

// ListDependencies returns a project's dependencies.
func (s *SQLite) ListDependencies(ctx context.Context, projectID int64) ([]domain.Dependency, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+depCols+` FROM dependencies WHERE project_id = ? ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Dependency{}
	for rows.Next() {
		d, err := scanDep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDependency returns a dependency by ID.
func (s *SQLite) GetDependency(ctx context.Context, id int64) (domain.Dependency, error) {
	d, err := scanDep(s.db.QueryRowContext(ctx, `SELECT `+depCols+` FROM dependencies WHERE id = ?`, id))
	return d, notFound(err, "dependency")
}

// CreateDependency inserts a dependency.
func (s *SQLite) CreateDependency(ctx context.Context, d *domain.Dependency) error {
	if d.Status == "" {
		d.Status = domain.DepUnknown
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO dependencies(project_id, name, kind, host, port, start_command, status, checked_at, error) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ProjectID, d.Name, d.Kind, d.Host, d.Port, nullStr(d.StartCommand), d.Status, nullTime(d.CheckedAt), nullStr(d.Error))
	if err != nil {
		return conflict(err, fmt.Sprintf("a dependency named %q already exists", d.Name))
	}
	d.ID, err = res.LastInsertId()
	return err
}

// UpdateDependency updates a dependency.
func (s *SQLite) UpdateDependency(ctx context.Context, d domain.Dependency) error {
	res, err := s.db.ExecContext(ctx, `UPDATE dependencies SET name = ?, kind = ?, host = ?, port = ?, start_command = ?, status = ?, checked_at = ?, error = ? WHERE id = ?`,
		d.Name, d.Kind, d.Host, d.Port, nullStr(d.StartCommand), d.Status, nullTime(d.CheckedAt), nullStr(d.Error), d.ID)
	if isUnique(err) {
		return conflict(err, fmt.Sprintf("a dependency named %q already exists", d.Name))
	}
	return affected(res, err, "dependency")
}

// DeleteDependency removes a dependency, its overrides and approvals.
func (s *SQLite) DeleteDependency(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM command_approvals WHERE kind = 'dependency' AND target_id = ?`, id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM dependencies WHERE id = ?`, id)
	return affected(res, err, "dependency")
}

// ---- overrides -------------------------------------------------------------

const svcOvCols = `profile_id, service_id, enabled, work_dir, command, args_json, port, health_url, env_json`

func scanSvcOverride(r scanner) (domain.ServiceOverride, error) {
	var o domain.ServiceOverride
	var wd, cmd, args, health, env sql.NullString
	var port sql.NullInt64
	if err := r.Scan(&o.ProfileID, &o.ServiceID, &o.Enabled, &wd, &cmd, &args, &port, &health, &env); err != nil {
		return o, err
	}
	o.WorkDir, o.Command, o.Port, o.HealthURL = strPtr(wd), strPtr(cmd), intPtr(port), strPtr(health)
	if args.Valid {
		o.Args = []string{}
		_ = json.Unmarshal([]byte(args.String), &o.Args)
	}
	if env.Valid {
		_ = json.Unmarshal([]byte(env.String), &o.Env)
	}
	return o, nil
}

// ListServiceOverrides returns overrides of an environment keyed by service ID.
func (s *SQLite) ListServiceOverrides(ctx context.Context, profileID int64) (map[int64]domain.ServiceOverride, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+svcOvCols+` FROM service_overrides WHERE profile_id = ?`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]domain.ServiceOverride{}
	for rows.Next() {
		o, err := scanSvcOverride(rows)
		if err != nil {
			return nil, err
		}
		out[o.ServiceID] = o
	}
	return out, rows.Err()
}

// GetServiceOverride returns one override.
func (s *SQLite) GetServiceOverride(ctx context.Context, profileID, serviceID int64) (domain.ServiceOverride, error) {
	o, err := scanSvcOverride(s.db.QueryRowContext(ctx, `SELECT `+svcOvCols+` FROM service_overrides WHERE profile_id = ? AND service_id = ?`, profileID, serviceID))
	return o, notFound(err, "override")
}

// PutServiceOverride upserts an override.
func (s *SQLite) PutServiceOverride(ctx context.Context, o domain.ServiceOverride) error {
	var args, env any
	if o.Args != nil {
		args = mustJSON(o.Args)
	}
	if o.Env != nil {
		env = mustJSON(o.Env)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO service_overrides(`+svcOvCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(profile_id, service_id) DO UPDATE SET enabled = excluded.enabled, work_dir = excluded.work_dir, command = excluded.command,
		args_json = excluded.args_json, port = excluded.port, health_url = excluded.health_url, env_json = excluded.env_json`,
		o.ProfileID, o.ServiceID, b2i(o.Enabled), nullStr(o.WorkDir), nullStr(o.Command), args, nullInt(o.Port), nullStr(o.HealthURL), env)
	return err
}

// DeleteServiceOverride removes an override (reset to base).
func (s *SQLite) DeleteServiceOverride(ctx context.Context, profileID, serviceID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM service_overrides WHERE profile_id = ? AND service_id = ?`, profileID, serviceID)
	return err
}

const depOvCols = `profile_id, dependency_id, enabled, host, port, start_command`

func scanDepOverride(r scanner) (domain.DependencyOverride, error) {
	var o domain.DependencyOverride
	var host, cmd sql.NullString
	var port sql.NullInt64
	if err := r.Scan(&o.ProfileID, &o.DependencyID, &o.Enabled, &host, &port, &cmd); err != nil {
		return o, err
	}
	o.Host, o.Port, o.StartCommand = strPtr(host), intPtr(port), strPtr(cmd)
	return o, nil
}

// ListDependencyOverrides returns overrides of an environment keyed by dependency ID.
func (s *SQLite) ListDependencyOverrides(ctx context.Context, profileID int64) (map[int64]domain.DependencyOverride, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+depOvCols+` FROM dependency_overrides WHERE profile_id = ?`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]domain.DependencyOverride{}
	for rows.Next() {
		o, err := scanDepOverride(rows)
		if err != nil {
			return nil, err
		}
		out[o.DependencyID] = o
	}
	return out, rows.Err()
}

// GetDependencyOverride returns one override.
func (s *SQLite) GetDependencyOverride(ctx context.Context, profileID, dependencyID int64) (domain.DependencyOverride, error) {
	o, err := scanDepOverride(s.db.QueryRowContext(ctx, `SELECT `+depOvCols+` FROM dependency_overrides WHERE profile_id = ? AND dependency_id = ?`, profileID, dependencyID))
	return o, notFound(err, "override")
}

// PutDependencyOverride upserts an override.
func (s *SQLite) PutDependencyOverride(ctx context.Context, o domain.DependencyOverride) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO dependency_overrides(`+depOvCols+`) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(profile_id, dependency_id) DO UPDATE SET enabled = excluded.enabled, host = excluded.host, port = excluded.port, start_command = excluded.start_command`,
		o.ProfileID, o.DependencyID, b2i(o.Enabled), nullStr(o.Host), nullInt(o.Port), nullStr(o.StartCommand))
	return err
}

// DeleteDependencyOverride removes an override.
func (s *SQLite) DeleteDependencyOverride(ctx context.Context, profileID, dependencyID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM dependency_overrides WHERE profile_id = ? AND dependency_id = ?`, profileID, dependencyID)
	return err
}

// ---- approvals -------------------------------------------------------------

// IsApproved reports whether hash is approved for the target.
func (s *SQLite) IsApproved(ctx context.Context, kind string, targetID int64, hash string) (bool, error) {
	if hash == "" {
		return false, nil
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM command_approvals WHERE kind = ? AND target_id = ? AND hash = ?`, kind, targetID, hash).Scan(&n)
	return n > 0, err
}

// Approve records an approval.
func (s *SQLite) Approve(ctx context.Context, kind string, targetID int64, hash string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO command_approvals(kind, target_id, hash, approved_at) VALUES (?, ?, ?, ?)`, kind, targetID, hash, now())
	return err
}

// Revoke removes an approval.
func (s *SQLite) Revoke(ctx context.Context, kind string, targetID int64, hash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM command_approvals WHERE kind = ? AND target_id = ? AND hash = ?`, kind, targetID, hash)
	return err
}

// RetainApprovals keeps only the listed hashes for a target.
func (s *SQLite) RetainApprovals(ctx context.Context, kind string, targetID int64, keep []string) error {
	q := `DELETE FROM command_approvals WHERE kind = ? AND target_id = ?`
	args := []any{kind, targetID}
	if len(keep) > 0 {
		q += ` AND hash NOT IN (?` + strings.Repeat(",?", len(keep)-1) + `)`
		for _, h := range keep {
			args = append(args, h)
		}
	}
	_, err := s.db.ExecContext(ctx, q, args...)
	return err
}

// ---- settings --------------------------------------------------------------

// GetSettings returns stored settings.
func (s *SQLite) GetSettings(ctx context.Context, projectID int64) (domain.Settings, bool, error) {
	st := domain.Settings{ProjectID: projectID}
	err := s.db.QueryRowContext(ctx, `SELECT shutdown_timeout_sec, start_order, health_timeout_sec, auto_restart, watch_files FROM settings WHERE project_id = ?`, projectID).
		Scan(&st.ShutdownTimeoutSec, &st.StartOrder, &st.HealthTimeoutSec, &st.AutoRestart, &st.WatchFiles)
	if errors.Is(err, sql.ErrNoRows) {
		return st, false, nil
	}
	return st, err == nil, err
}

// PutSettings upserts settings.
func (s *SQLite) PutSettings(ctx context.Context, st domain.Settings) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(project_id, shutdown_timeout_sec, start_order, health_timeout_sec, auto_restart, watch_files) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET shutdown_timeout_sec = excluded.shutdown_timeout_sec, start_order = excluded.start_order,
		health_timeout_sec = excluded.health_timeout_sec, auto_restart = excluded.auto_restart, watch_files = excluded.watch_files`,
		st.ProjectID, st.ShutdownTimeoutSec, st.StartOrder, st.HealthTimeoutSec, b2i(st.AutoRestart), b2i(st.WatchFiles))
	return err
}
