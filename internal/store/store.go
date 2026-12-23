// Package store defines repository interfaces and their SQLite
// implementation (modernc.org/sqlite: pure Go, works with CGO_ENABLED=0).
package store

import (
	"context"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// ErrNotFound is returned when a row does not exist. It wraps domain.ErrNotFound.
var ErrNotFound = domain.ErrNotFound

// Approval kinds.
const (
	ApprovalService    = "service"
	ApprovalDependency = "dependency"
)

// Projects persists imported projects and their last analysis.
type Projects interface {
	CreateProject(ctx context.Context, p *domain.Project) error
	GetProject(ctx context.Context, id int64) (domain.Project, error)
	GetProjectByPath(ctx context.Context, path string) (domain.Project, error)
	ListProjects(ctx context.Context) ([]domain.Project, error)
	UpdateProject(ctx context.Context, p domain.Project) error
	DeleteProject(ctx context.Context, id int64) error
	SaveAnalysis(ctx context.Context, projectID int64, a *domain.Analysis, at time.Time) error
	GetAnalysis(ctx context.Context, projectID int64) (*domain.Analysis, error)
	SetStale(ctx context.Context, projectID int64, stale bool) error
}

// Variables persists user-confirmed variable flags.
type Variables interface {
	ListVariableMeta(ctx context.Context, projectID int64) (map[string]domain.VariableMeta, error)
	EnsureVariables(ctx context.Context, projectID int64, names []string) error
	SaveVariableMeta(ctx context.Context, m domain.VariableMeta) (domain.VariableMeta, error)
}

// Profiles persists environments and their (sealed) values.
type Profiles interface {
	ListProfiles(ctx context.Context, projectID int64) ([]domain.Profile, error)
	GetProfile(ctx context.Context, id int64) (domain.Profile, error)
	CreateProfile(ctx context.Context, p *domain.Profile) error
	UpdateProfile(ctx context.Context, p domain.Profile) error
	DeleteProfile(ctx context.Context, id int64) error
	ListProfileVars(ctx context.Context, profileID int64) ([]domain.StoredProfileVariable, error)
	GetProfileVar(ctx context.Context, profileID int64, name string) (domain.StoredProfileVariable, error)
	UpsertProfileVar(ctx context.Context, v *domain.StoredProfileVariable) error
	DeleteProfileVar(ctx context.Context, profileID int64, name string) error
}

// Services persists base service configuration.
type Services interface {
	ListServices(ctx context.Context, projectID int64) ([]domain.Service, error)
	GetService(ctx context.Context, id int64) (domain.Service, error)
	CreateService(ctx context.Context, s *domain.Service) error
	UpdateService(ctx context.Context, s domain.Service) error
	DeleteService(ctx context.Context, id int64) error
}

// Dependencies persists base dependency configuration and probe status.
type Dependencies interface {
	ListDependencies(ctx context.Context, projectID int64) ([]domain.Dependency, error)
	GetDependency(ctx context.Context, id int64) (domain.Dependency, error)
	CreateDependency(ctx context.Context, d *domain.Dependency) error
	UpdateDependency(ctx context.Context, d domain.Dependency) error
	DeleteDependency(ctx context.Context, id int64) error
}

// Overrides persists per-environment service/dependency overrides.
type Overrides interface {
	ListServiceOverrides(ctx context.Context, profileID int64) (map[int64]domain.ServiceOverride, error)
	GetServiceOverride(ctx context.Context, profileID, serviceID int64) (domain.ServiceOverride, error)
	PutServiceOverride(ctx context.Context, o domain.ServiceOverride) error
	DeleteServiceOverride(ctx context.Context, profileID, serviceID int64) error
	ListDependencyOverrides(ctx context.Context, profileID int64) (map[int64]domain.DependencyOverride, error)
	GetDependencyOverride(ctx context.Context, profileID, dependencyID int64) (domain.DependencyOverride, error)
	PutDependencyOverride(ctx context.Context, o domain.DependencyOverride) error
	DeleteDependencyOverride(ctx context.Context, profileID, dependencyID int64) error
}

// Approvals persists approved effective-command hashes.
type Approvals interface {
	IsApproved(ctx context.Context, kind string, targetID int64, hash string) (bool, error)
	Approve(ctx context.Context, kind string, targetID int64, hash string) error
	Revoke(ctx context.Context, kind string, targetID int64, hash string) error
	// RetainApprovals deletes approvals of a target whose hash is not in keep.
	RetainApprovals(ctx context.Context, kind string, targetID int64, keep []string) error
}

// Settings persists per-project runtime settings.
type Settings interface {
	// GetSettings returns ok=false when the project has no stored settings.
	GetSettings(ctx context.Context, projectID int64) (domain.Settings, bool, error)
	PutSettings(ctx context.Context, s domain.Settings) error
}

// Store groups every repository.
type Store interface {
	Projects
	Variables
	Profiles
	Services
	Dependencies
	Overrides
	Approvals
	Settings
	Close() error
}
