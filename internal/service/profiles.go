package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/envdiscovery"
	"github.com/devtakeoff/devtakeoff/internal/resolve"
)

// MaxImportSize caps imported files/content.
const MaxImportSize = 1 << 20

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]*$`)

// profileFor returns the requested environment of a project, or the active one.
func (s *Service) profileFor(ctx context.Context, p domain.Project, profileID *int64) (domain.Profile, error) {
	if profileID != nil && *profileID > 0 {
		pr, err := s.store.GetProfile(ctx, *profileID)
		if err != nil {
			return pr, err
		}
		if pr.ProjectID != p.ID {
			return domain.Profile{}, domain.NotFound("environment")
		}
		return pr, nil
	}
	if p.ActiveProfileID != nil {
		if pr, err := s.store.GetProfile(ctx, *p.ActiveProfileID); err == nil {
			return pr, nil
		}
	}
	list, err := s.store.ListProfiles(ctx, p.ID)
	if err != nil {
		return domain.Profile{}, err
	}
	if len(list) == 0 {
		return domain.Profile{}, domain.NewError(domain.ErrConflict, "NO_ENVIRONMENT", "the project has no environment", "Create an environment first.")
	}
	return list[0], nil
}

func (s *Service) projectProfile(ctx context.Context, projectID, profileID int64) (domain.Project, domain.Profile, error) {
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return p, domain.Profile{}, err
	}
	pid := profileID
	pr, err := s.profileFor(ctx, p, &pid)
	return p, pr, err
}

func plainMap(vals map[string]envdiscovery.ProfileValue) map[string]string {
	out := make(map[string]string, len(vals))
	for k, v := range vals {
		out[k] = v.Value
	}
	return out
}

func secretValues(vals map[string]envdiscovery.ProfileValue) []string {
	var out []string
	for _, v := range vals {
		if v.Secret && v.Value != "" {
			out = append(out, v.Value)
		}
	}
	return out
}

// ---- environments (profiles) ----------------------------------------------

// ListProfiles returns a project's environments.
func (s *Service) ListProfiles(ctx context.Context, projectID int64) ([]domain.Profile, error) {
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	return s.store.ListProfiles(ctx, projectID)
}

// ProfileInput creates or updates an environment.
type ProfileInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	CopyFromID  *int64  `json:"copyFromId"`
	EnvKey      *string `json:"envKey"`
	Color       *string `json:"color"`
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(name string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 16 {
		s = strings.TrimRight(s[:16], "-")
	}
	if !domain.ValidEnvKey(s) {
		s = "env-" + s
		if len(s) > 16 {
			s = strings.TrimRight(s[:16], "-")
		}
	}
	if !domain.ValidEnvKey(s) {
		s = "env"
	}
	return s
}

// CreateProfile creates a custom environment, optionally copying values and
// overrides from another one.
func (s *Service) CreateProfile(ctx context.Context, projectID int64, in ProfileInput) (domain.Profile, error) {
	if err := s.readOnly(); err != nil {
		return domain.Profile{}, err
	}
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return domain.Profile{}, err
	}
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return domain.Profile{}, domain.Invalid("name is required", "Give the environment a name such as Staging.")
	}
	existing, err := s.store.ListProfiles(ctx, projectID)
	if err != nil {
		return domain.Profile{}, err
	}
	used := map[string]bool{}
	for _, e := range existing {
		used[e.EnvKey] = true
	}
	pr := domain.Profile{ProjectID: projectID, Name: strings.TrimSpace(*in.Name), Color: domain.ColorGray}
	if in.Description != nil {
		pr.Description = *in.Description
	}
	if in.Color != nil {
		if !domain.ValidColor(*in.Color) {
			return pr, domain.Invalid("color must be blue, amber, violet or gray", "")
		}
		pr.Color = *in.Color
	}
	if in.EnvKey != nil && *in.EnvKey != "" {
		if !domain.ValidEnvKey(*in.EnvKey) {
			return pr, domain.Invalid("envKey must match [a-z][a-z0-9-]{1,15}", "Use a short lowercase slug such as staging.")
		}
		if used[*in.EnvKey] {
			return pr, domain.NewError(domain.ErrConflict, "ALREADY_EXISTS", fmt.Sprintf("an environment with key %q already exists", *in.EnvKey), "Choose another key.")
		}
		pr.EnvKey = *in.EnvKey
	} else {
		base := slugify(pr.Name)
		pr.EnvKey = base
		for i := 2; used[pr.EnvKey]; i++ {
			suffix := "-" + strconv.Itoa(i)
			b := base
			if len(b)+len(suffix) > 16 {
				b = b[:16-len(suffix)]
			}
			pr.EnvKey = b + suffix
		}
	}
	var src *domain.Profile
	if in.CopyFromID != nil {
		sp, err := s.store.GetProfile(ctx, *in.CopyFromID)
		if err != nil || sp.ProjectID != p.ID {
			return pr, domain.NotFound("source environment")
		}
		src = &sp
	}
	pr.LinkedFiles = []string{}
	if src != nil {
		pr.LinkedFiles = append(pr.LinkedFiles, src.LinkedFiles...)
		pr.LinksCustomized = src.LinksCustomized
	} else if a, err := s.store.GetAnalysis(ctx, projectID); err == nil {
		var files []string
		for _, cf := range a.ConfigFiles {
			if cf.Format == domain.MethodDotenv {
				files = append(files, cf.Path)
			}
		}
		pr.LinkedFiles = resolve.AutoLink(files, pr.EnvKey)
	}
	if err := s.store.CreateProfile(ctx, &pr); err != nil {
		return pr, err
	}
	if src != nil {
		vars, err := s.store.ListProfileVars(ctx, src.ID)
		if err != nil {
			return pr, err
		}
		for _, v := range vars {
			nv := domain.StoredProfileVariable{ProfileID: pr.ID, Name: v.Name, SealedValue: v.SealedValue, Secret: v.Secret}
			if err := s.store.UpsertProfileVar(ctx, &nv); err != nil {
				return pr, err
			}
		}
		sov, err := s.store.ListServiceOverrides(ctx, src.ID)
		if err != nil {
			return pr, err
		}
		for _, o := range sov {
			o.ProfileID = pr.ID
			if err := s.store.PutServiceOverride(ctx, o); err != nil {
				return pr, err
			}
		}
		dov, err := s.store.ListDependencyOverrides(ctx, src.ID)
		if err != nil {
			return pr, err
		}
		for _, o := range dov {
			o.ProfileID = pr.ID
			if err := s.store.PutDependencyOverride(ctx, o); err != nil {
				return pr, err
			}
		}
	}
	return s.store.GetProfile(ctx, pr.ID)
}

// UpdateProfile renames or recolors an environment. Built-in keys are fixed.
func (s *Service) UpdateProfile(ctx context.Context, projectID, profileID int64, in ProfileInput) (domain.Profile, error) {
	if err := s.readOnly(); err != nil {
		return domain.Profile{}, err
	}
	_, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return pr, err
	}
	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" {
			return pr, domain.Invalid("name must not be empty", "")
		}
		pr.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		pr.Description = *in.Description
	}
	if in.Color != nil {
		if !domain.ValidColor(*in.Color) {
			return pr, domain.Invalid("color must be blue, amber, violet or gray", "")
		}
		pr.Color = *in.Color
	}
	if in.EnvKey != nil && *in.EnvKey != pr.EnvKey {
		if pr.Builtin {
			return pr, domain.NewError(domain.ErrConflict, "BUILTIN_ENVIRONMENT", "the key of a built-in environment can't be changed", "Rename it instead, or create a custom environment.")
		}
		if !domain.ValidEnvKey(*in.EnvKey) {
			return pr, domain.Invalid("envKey must match [a-z][a-z0-9-]{1,15}", "")
		}
		pr.EnvKey = *in.EnvKey
	}
	if err := s.store.UpdateProfile(ctx, pr); err != nil {
		return pr, err
	}
	return s.store.GetProfile(ctx, pr.ID)
}

// DeleteProfile deletes a custom environment.
func (s *Service) DeleteProfile(ctx context.Context, projectID, profileID int64) error {
	if err := s.readOnly(); err != nil {
		return err
	}
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return err
	}
	if pr.Builtin {
		return domain.NewError(domain.ErrConflict, "BUILTIN_ENVIRONMENT",
			fmt.Sprintf("%s is a built-in environment and can't be deleted", pr.Name),
			"Built-in environments (Dev, UAT, QA) can be renamed or emptied instead.")
	}
	if err := s.store.DeleteProfile(ctx, pr.ID); err != nil {
		return err
	}
	if p.ActiveProfileID != nil && *p.ActiveProfileID == pr.ID {
		p.ActiveProfileID = nil
		if list, err := s.store.ListProfiles(ctx, p.ID); err == nil && len(list) > 0 {
			id := list[0].ID
			p.ActiveProfileID = &id
		}
		return s.store.UpdateProject(ctx, p)
	}
	return nil
}

// ActivateProfile makes an environment the active one.
func (s *Service) ActivateProfile(ctx context.Context, projectID, profileID int64) (domain.Project, error) {
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return p, err
	}
	id := pr.ID
	p.ActiveProfileID = &id
	if err := s.store.UpdateProject(ctx, p); err != nil {
		return p, err
	}
	return s.store.GetProject(ctx, projectID)
}

func toAPIVar(v domain.StoredProfileVariable, plain string, secret bool) domain.ProfileVariable {
	out := domain.ProfileVariable{ID: v.ID, ProfileID: v.ProfileID, Name: v.Name, Secret: secret, UpdatedAt: v.UpdatedAt}
	if secret {
		m := domain.MaskedValue
		out.Masked = &m
	} else {
		val := domain.MaskURLPasswords(plain)
		out.Value = &val
	}
	return out
}

// ListProfileVars returns an environment's values with secrets masked.
func (s *Service) ListProfileVars(ctx context.Context, projectID, profileID int64) ([]domain.ProfileVariable, error) {
	_, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return nil, err
	}
	stored, err := s.store.ListProfileVars(ctx, pr.ID)
	if err != nil {
		return nil, err
	}
	meta, err := s.store.ListVariableMeta(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProfileVariable, 0, len(stored))
	for _, v := range stored {
		plain, err := s.sealer.Open(v.SealedValue)
		if err != nil {
			return nil, domain.NewError(domain.ErrUnprocessable, "DECRYPT_FAILED", "cannot decrypt the local value of "+v.Name, "Re-enter the value.")
		}
		var m *domain.VariableMeta
		if mm, ok := meta[v.Name]; ok {
			m = &mm
		}
		out = append(out, toAPIVar(v, plain, envdiscovery.IsSecret(v.Name, m, v.Secret)))
	}
	return out, nil
}

// PutVarInput sets a value.
type PutVarInput struct {
	Value  *string `json:"value"`
	Secret *bool   `json:"secret"`
}

// PutProfileVar creates or updates a value (sealed at rest).
func (s *Service) PutProfileVar(ctx context.Context, projectID, profileID int64, name string, in PutVarInput) (domain.ProfileVariable, error) {
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return domain.ProfileVariable{}, err
	}
	if !varNameRe.MatchString(name) {
		return domain.ProfileVariable{}, domain.Invalid("invalid variable name", "Use letters, digits and underscores, e.g. DATABASE_URL.")
	}
	if in.Value == nil {
		return domain.ProfileVariable{}, domain.Invalid("value is required", `Send {"value": "..."}; use "" for an empty value.`)
	}
	if strings.Contains(*in.Value, domain.URLPasswordMask) {
		// A displayed URL came back with its password masked: keep the real one.
		if r, rerr := s.resolveEnv(ctx, p, pr); rerr == nil {
			if cur, ok := r.values[name]; ok && cur.Value != *in.Value && domain.MaskURLPasswords(cur.Value) == *in.Value {
				v := cur.Value
				in.Value = &v
			}
		}
	}
	meta, err := s.store.ListVariableMeta(ctx, projectID)
	if err != nil {
		return domain.ProfileVariable{}, err
	}
	var m *domain.VariableMeta
	if mm, ok := meta[name]; ok {
		m = &mm
	}
	existingSecret := false
	if existing, gerr := s.store.GetProfileVar(ctx, pr.ID, name); gerr == nil {
		existingSecret = existing.Secret
	}
	secret := envdiscovery.IsSecret(name, m, existingSecret)
	if in.Secret != nil {
		if !*in.Secret && s.secretsOff() {
			return domain.ProfileVariable{}, errSecretsDisabled()
		}
		secret = *in.Secret
	}
	if s.secretsOff() && (secret || domain.IsSecretName(name)) {
		return domain.ProfileVariable{}, errSecretsDisabled()
	}
	if s.Hosted() {
		if err := s.hostedLimits(ctx, pr.ID, name, *in.Value); err != nil {
			return domain.ProfileVariable{}, err
		}
	}
	sealed, err := s.sealer.Seal(*in.Value)
	if err != nil {
		return domain.ProfileVariable{}, fmt.Errorf("seal value: %w", err)
	}
	v := domain.StoredProfileVariable{ProfileID: pr.ID, Name: name, SealedValue: sealed, Secret: secret}
	if err := s.store.UpsertProfileVar(ctx, &v); err != nil {
		return domain.ProfileVariable{}, err
	}
	if err := s.store.EnsureVariables(ctx, projectID, []string{name}); err != nil {
		return domain.ProfileVariable{}, err
	}
	return toAPIVar(v, *in.Value, secret), nil
}

// DeleteProfileVar removes a value.
func (s *Service) DeleteProfileVar(ctx context.Context, projectID, profileID int64, name string) error {
	_, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return err
	}
	return s.store.DeleteProfileVar(ctx, pr.ID, name)
}

// RevealProfileVar returns a plaintext value (local mode only).
func (s *Service) RevealProfileVar(ctx context.Context, projectID, profileID int64, name string) (string, error) {
	if s.secretsOff() {
		return "", errSecretsDisabled()
	}
	_, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return "", err
	}
	v, err := s.store.GetProfileVar(ctx, pr.ID, name)
	if err != nil {
		return "", err
	}
	plain, err := s.sealer.Open(v.SealedValue)
	if err != nil {
		return "", domain.NewError(domain.ErrUnprocessable, "DECRYPT_FAILED", "cannot decrypt the value of "+name, "Re-enter the value.")
	}
	return plain, nil
}

// ImportVarsInput imports values from a project file or pasted content.
type ImportVarsInput struct {
	FilePath  string `json:"filePath"`
	Content   string `json:"content"`
	Overwrite bool   `json:"overwrite"`
}

// ImportResult reports an import.
type ImportResult struct {
	Imported       int      `json:"imported"`
	Skipped        int      `json:"skipped"`
	SkippedSecrets []string `json:"skippedSecrets"`
}

// ImportVariables imports KEY=VALUE pairs into an environment. Existing
// values are kept unless overwrite is set. The project file is only read.
func (s *Service) ImportVariables(ctx context.Context, projectID, profileID int64, in ImportVarsInput) (ImportResult, error) {
	res := ImportResult{SkippedSecrets: []string{}}
	_, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return res, err
	}
	var entries []configfiles.Entry
	switch {
	case in.FilePath != "":
		return res, domain.NewError(domain.ErrInvalid, "USE_LINKED_FILES",
			"project files are linked, not copied", "Link the file to the environment (PUT .../linked-files); paste content to copy values.")
	case in.Content != "":
		if len(in.Content) > MaxImportSize {
			return res, domain.Invalid("content larger than 1 MiB", "")
		}
		entries, _ = configfiles.ParseDotenv([]byte(in.Content))
	default:
		return res, domain.Invalid("filePath or content is required", "")
	}
	existing, err := s.store.ListProfileVars(ctx, pr.ID)
	if err != nil {
		return res, err
	}
	have := map[string]bool{}
	for _, v := range existing {
		have[v.Name] = true
	}
	meta, _ := s.store.ListVariableMeta(ctx, projectID)
	var names []string
	for _, e := range entries {
		var m *domain.VariableMeta
		if mm, ok := meta[e.Key]; ok {
			m = &mm
		}
		secret := envdiscovery.IsSecret(e.Key, m, false)
		if s.secretsOff() && (secret || domain.IsSecretName(e.Key)) {
			res.Skipped++
			res.SkippedSecrets = append(res.SkippedSecrets, e.Key)
			continue
		}
		if have[e.Key] && !in.Overwrite {
			res.Skipped++
			continue
		}
		if s.Hosted() {
			if err := s.hostedLimits(ctx, pr.ID, e.Key, e.Value); err != nil {
				return res, err
			}
		}
		sealed, err := s.sealer.Seal(e.Value)
		if err != nil {
			return res, fmt.Errorf("seal value: %w", err)
		}
		v := domain.StoredProfileVariable{ProfileID: pr.ID, Name: e.Key, SealedValue: sealed, Secret: secret}
		if err := s.store.UpsertProfileVar(ctx, &v); err != nil {
			return res, err
		}
		have[e.Key] = true
		names = append(names, e.Key)
		res.Imported++
	}
	if err := s.store.EnsureVariables(ctx, projectID, names); err != nil {
		return res, err
	}
	return res, nil
}

// ExportInput writes an environment to a dotenv file in the project.
type ExportInput struct {
	FileName     string `json:"fileName"`
	Confirm      bool   `json:"confirm"`
	Overwrite    bool   `json:"overwrite"`
	AllowTracked bool   `json:"allowTracked"`
}

// ExportProfile writes the environment's values (plaintext, by nature of
// .env files) into the project. Requires confirm, local mode, a git-ignored
// target (unless allowTracked) and no existing file (unless overwrite).
func (s *Service) ExportProfile(ctx context.Context, projectID, profileID int64, in ExportInput) (string, error) {
	if s.Hosted() {
		return "", errExecutionDisabled()
	}
	if !in.Confirm {
		return "", errConfirm("Writing a file into the project")
	}
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(in.FileName) == "" {
		return "", domain.Invalid("fileName is required", "For example .env.local")
	}
	rel, err := projectRelPath(p.Path, in.FileName)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return "", domain.Invalid("fileName must name a file", "")
	}
	target := filepath.Join(p.Path, filepath.FromSlash(rel))
	if dir := filepath.Dir(target); true {
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil || !within(p.Path, realDir) {
			return "", domain.Invalid("the target directory must exist inside the project", "")
		}
	}
	if st, err := os.Lstat(target); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || st.IsDir() {
			return "", domain.Invalid("refusing to write through a symlink or over a directory", "")
		}
		if !in.Overwrite {
			return "", domain.NewError(domain.ErrConflict, "FILE_EXISTS", rel+" already exists", `Send "overwrite": true to replace it.`)
		}
	}
	if !in.AllowTracked {
		if repo, ignored := gitIgnoreStatus(ctx, p.Path, rel); repo && !ignored {
			return "", domain.NewError(domain.ErrConflict, "EXPORT_NOT_IGNORED",
				rel+" is inside a git repository but not covered by .gitignore, so plaintext values could be committed",
				`Add it to .gitignore, or send "allowTracked": true to write it anyway.`)
		}
	}
	r, err := s.resolveEnv(ctx, p, pr)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(r.values))
	for n, v := range r.values {
		if v.Source != domain.SourceShell {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("# Exported by DevTakeoff from environment " + pr.Name + ". Contains plaintext values: do not commit.\n")
	for _, n := range names {
		b.WriteString(n + "=" + dotenvQuote(r.values[n].Value) + "\n")
	}
	if err := os.WriteFile(target, []byte(b.String()), 0o600); err != nil {
		return "", domain.NewError(domain.ErrUnprocessable, "WRITE_FAILED", "could not write the file", "Check directory permissions.")
	}
	s.log.Info("environment exported", "project", p.Name, "environment", pr.EnvKey, "file", rel, "variables", len(names))
	return target, nil
}

func dotenvQuote(v string) string {
	if v == "" {
		return ""
	}
	if !strings.ContainsAny(v, " \t#\"'\\\n$") {
		return v
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(v) + `"`
}

// ---- compare ---------------------------------------------------------------

// DiffProfiles compares two environments without exposing secret values.
func (s *Service) DiffProfiles(ctx context.Context, projectID, leftID, rightID int64) (domain.ProfileDiff, error) {
	p, left, err := s.projectProfile(ctx, projectID, leftID)
	if err != nil {
		return domain.ProfileDiff{}, err
	}
	_, right, err := s.projectProfile(ctx, projectID, rightID)
	if err != nil {
		return domain.ProfileDiff{}, err
	}
	lr, err := s.resolveEnv(ctx, p, left)
	if err != nil {
		return domain.ProfileDiff{}, err
	}
	rr, err := s.resolveEnv(ctx, p, right)
	if err != nil {
		return domain.ProfileDiff{}, err
	}
	lv, rv := lr.profileValues(), rr.profileValues()
	d := domain.ProfileDiff{Left: left.Name, Right: right.Name, Entries: []domain.ProfileDiffEntry{}, Config: []domain.ConfigDiffEntry{}}
	names := map[string]bool{}
	for n := range lv {
		names[n] = true
	}
	for n := range rv {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		l, lok := lv[n]
		r, rok := rv[n]
		e := domain.ProfileDiffEntry{Name: n, Secret: l.Secret || r.Secret}
		switch {
		case lok && !rok:
			e.Status = "only-left"
		case rok && !lok:
			e.Status = "only-right"
		case l.Value != r.Value:
			e.Status = "different"
		default:
			e.Status = "same"
		}
		d.Entries = append(d.Entries, e)
	}
	lc, err := s.effectiveConfig(ctx, p, left, lr)
	if err != nil {
		return d, err
	}
	rc, err := s.effectiveConfig(ctx, p, right, rr)
	if err != nil {
		return d, err
	}
	d.Config = diffConfig(lc, rc)
	return d, nil
}

func strOrNil(s string, ok bool) *string {
	if !ok {
		return nil
	}
	return &s
}

func diffConfig(l, r domain.EffectiveConfig) []domain.ConfigDiffEntry {
	out := []domain.ConfigDiffEntry{}
	add := func(item, field string, lv, rv *string) {
		if (lv == nil) != (rv == nil) || (lv != nil && *lv != *rv) {
			out = append(out, domain.ConfigDiffEntry{Item: item, Field: field, Left: lv, Right: rv})
		}
	}
	intStr := func(p *int) *string {
		if p == nil {
			return nil
		}
		s := strconv.Itoa(*p)
		return &s
	}
	rs := map[string]domain.EffectiveService{}
	for _, s := range r.Services {
		rs[s.Name] = s
	}
	for _, ls := range l.Services {
		rsv, ok := rs[ls.Name]
		if !ok {
			continue
		}
		item := "service " + ls.Name
		add(item, "enabled", strOrNil(strconv.FormatBool(ls.Enabled), true), strOrNil(strconv.FormatBool(rsv.Enabled), true))
		add(item, "workDir", &ls.WorkDir, &rsv.WorkDir)
		add(item, "command", &ls.Command, &rsv.Command)
		la, ra := strings.Join(ls.Args, " "), strings.Join(rsv.Args, " ")
		add(item, "args", &la, &ra)
		add(item, "port", intStr(ls.Port), intStr(rsv.Port))
		add(item, "healthUrl", ls.HealthURL, rsv.HealthURL)
		keys := map[string]bool{}
		for k := range ls.Env {
			keys[k] = true
		}
		for k := range rsv.Env {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			lv, lok := ls.Env[k]
			rv, rok := rsv.Env[k]
			if lok == rok && lv == rv {
				continue
			}
			if domain.IsSecretName(k) {
				lv, rv = domain.MaskedValue, domain.MaskedValue
			}
			out = append(out, domain.ConfigDiffEntry{Item: item, Field: "env." + k,
				Left: strOrNil(domain.MaskURLPasswords(lv), lok), Right: strOrNil(domain.MaskURLPasswords(rv), rok)})
		}
	}
	rd := map[string]domain.EffectiveDependency{}
	for _, d := range r.Dependencies {
		rd[d.Name] = d
	}
	for _, ld := range l.Dependencies {
		rdep, ok := rd[ld.Name]
		if !ok {
			continue
		}
		item := "dependency " + ld.Name
		add(item, "enabled", strOrNil(strconv.FormatBool(ld.Enabled), true), strOrNil(strconv.FormatBool(rdep.Enabled), true))
		add(item, "host", &ld.Host, &rdep.Host)
		lp, rp := ld.Port, rdep.Port
		add(item, "port", intStr(&lp), intStr(&rp))
		add(item, "startCommand", ld.StartCommand, rdep.StartCommand)
	}
	return out
}

// Suggestions lists env-specific config files that can be imported into the
// matching environment. Files are never imported automatically.
func (s *Service) Suggestions(ctx context.Context, projectID int64) ([]domain.ProfileSuggestion, error) {
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	a, err := s.store.GetAnalysis(ctx, projectID)
	if err != nil {
		return nil, err
	}
	profiles, err := s.store.ListProfiles(ctx, projectID)
	if err != nil {
		return nil, err
	}
	byKey := map[string]int64{}
	for _, p := range profiles {
		byKey[p.EnvKey] = p.ID
	}
	out := []domain.ProfileSuggestion{}
	for _, cf := range a.ConfigFiles {
		if cf.EnvKey == nil {
			continue
		}
		sg := domain.ProfileSuggestion{EnvKey: *cf.EnvKey, File: cf.Path, Format: cf.Format, VariableCount: cf.VariableCount}
		if id, ok := byKey[*cf.EnvKey]; ok {
			id := id
			sg.ProfileID = &id
		}
		out = append(out, sg)
	}
	return out, nil
}

// hostedLimits caps local values on the public demo.
func (s *Service) hostedLimits(ctx context.Context, profileID int64, name, value string) error {
	if len(value) > HostedMaxValueBytes {
		return domain.Invalid("values are limited to 4 KiB in the demo", "")
	}
	if _, err := s.store.GetProfileVar(ctx, profileID, name); err == nil {
		return nil
	}
	vars, err := s.store.ListProfileVars(ctx, profileID)
	if err != nil {
		return err
	}
	if len(vars) >= HostedMaxLocalVars {
		return domain.Invalid("the demo allows at most 200 local values per environment", "Delete some values first.")
	}
	return nil
}
