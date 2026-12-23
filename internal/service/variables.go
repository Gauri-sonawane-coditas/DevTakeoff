package service

import (
	"context"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/envdiscovery"
)

// inventory builds the variable inventory against an environment's values.
func (s *Service) inventory(ctx context.Context, projectID int64, vals map[string]envdiscovery.ProfileValue) ([]domain.DiscoveredVariable, *domain.Analysis, error) {
	a, err := s.store.GetAnalysis(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	meta, err := s.store.ListVariableMeta(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	return envdiscovery.Build(envdiscovery.Input{Refs: a.Refs, Meta: meta, Profile: vals}), a, nil
}

// ListVariables returns the inventory computed against the active
// environment, filtered by status and a case-insensitive name query.
func (s *Service) ListVariables(ctx context.Context, projectID int64, status, q string) ([]domain.DiscoveredVariable, error) {
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var vals map[string]envdiscovery.ProfileValue
	if pr, err := s.profileFor(ctx, p, nil); err == nil {
		if vals, err = s.envValues(ctx, projectID, pr.ID); err != nil {
			return nil, err
		}
	}
	all, _, err := s.inventory(ctx, projectID, vals)
	if err != nil {
		return nil, err
	}
	q = strings.ToLower(strings.TrimSpace(q))
	out := []domain.DiscoveredVariable{}
	for _, v := range all {
		if status != "" && v.Status != status {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(v.Name), q) {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// PatchVariableInput confirms whether a variable is required/secret.
type PatchVariableInput struct {
	Required *string `json:"required"`
	Secret   *bool   `json:"secret"`
}

// PatchVariable stores user-confirmed flags for a variable.
func (s *Service) PatchVariable(ctx context.Context, projectID int64, name string, in PatchVariableInput) (domain.DiscoveredVariable, error) {
	if err := s.readOnly(); err != nil {
		return domain.DiscoveredVariable{}, err
	}
	if in.Required != nil {
		switch *in.Required {
		case domain.RequiredUnknown, domain.RequiredRequired, domain.RequiredOptional:
		default:
			return domain.DiscoveredVariable{}, domain.Invalid("required must be unknown, required or optional", "")
		}
	}
	vars, err := s.ListVariables(ctx, projectID, "", "")
	if err != nil {
		return domain.DiscoveredVariable{}, err
	}
	found := false
	for _, v := range vars {
		if v.Name == name {
			found = true
		}
	}
	if !found {
		return domain.DiscoveredVariable{}, domain.NotFound("variable")
	}
	meta, err := s.store.ListVariableMeta(ctx, projectID)
	if err != nil {
		return domain.DiscoveredVariable{}, err
	}
	m, ok := meta[name]
	if !ok {
		m = domain.VariableMeta{ProjectID: projectID, Name: name, Required: domain.RequiredUnknown}
	}
	if in.Required != nil {
		m.Required = *in.Required
	}
	if in.Secret != nil {
		if !*in.Secret && s.secretsOff() {
			return domain.DiscoveredVariable{}, errSecretsDisabled()
		}
		b := *in.Secret
		m.Secret = &b
	}
	if _, err := s.store.SaveVariableMeta(ctx, m); err != nil {
		return domain.DiscoveredVariable{}, err
	}
	vars, err = s.ListVariables(ctx, projectID, "", "")
	if err != nil {
		return domain.DiscoveredVariable{}, err
	}
	for _, v := range vars {
		if v.Name == name {
			return v, nil
		}
	}
	return domain.DiscoveredVariable{}, domain.NotFound("variable")
}

// Matrix compares every variable across all environments. Secret values are
// never included (values[env] is always null for secrets).
func (s *Service) Matrix(ctx context.Context, projectID int64) (domain.VariableMatrix, error) {
	profiles, err := s.ListProfiles(ctx, projectID)
	if err != nil {
		return domain.VariableMatrix{}, err
	}
	m := domain.VariableMatrix{Environments: []domain.MatrixEnv{}, Rows: []domain.MatrixRow{}}
	proj, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return m, err
	}
	perEnv := make([]map[string]envdiscovery.ProfileValue, len(profiles))
	perSrc := make([]*resolvedEnv, len(profiles))
	union := map[string]envdiscovery.ProfileValue{}
	for i, p := range profiles {
		m.Environments = append(m.Environments, domain.MatrixEnv{ProfileID: p.ID, EnvKey: p.EnvKey, Name: p.Name})
		r, err := s.resolveEnv(ctx, proj, p)
		if err != nil {
			return m, err
		}
		vals := r.profileValues()
		perEnv[i], perSrc[i] = vals, r
		for k, v := range vals {
			u := union[k]
			u.Secret = u.Secret || v.Secret
			union[k] = u
		}
	}
	inv, _, err := s.inventory(ctx, projectID, union)
	if err != nil {
		return m, err
	}
	for _, v := range inv {
		row := domain.MatrixRow{Name: v.Name, Secret: v.Secret || union[v.Name].Secret, Required: v.Required,
			Status: map[string]string{}, Values: map[string]*string{}, Sources: map[string]string{}}
		for i, p := range profiles {
			val, ok := perEnv[i][v.Name]
			row.Sources[p.EnvKey] = domain.SourceNone
			if rv, has := perSrc[i].values[v.Name]; has {
				row.Sources[p.EnvKey] = rv.Source
			}
			switch {
			case !ok:
				row.Status[p.EnvKey] = domain.CellMissing
			case strings.TrimSpace(val.Value) == "":
				row.Status[p.EnvKey] = domain.CellEmpty
			default:
				row.Status[p.EnvKey] = domain.CellSet
			}
			// Values are never sent in the matrix (names, status and source only).
			row.Values[p.EnvKey] = nil
		}
		m.Rows = append(m.Rows, row)
	}
	return m, nil
}
