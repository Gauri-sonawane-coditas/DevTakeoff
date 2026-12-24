package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func openTest(t *testing.T) (*SQLite, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "devtakeoff.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func ip(i int) *int       { return &i }
func sp(s string) *string { return &s }

func TestMigrationsIdempotentAndPermissions(t *testing.T) {
	s, path := openTest(t)
	s.Close()
	s2, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	var n int
	if err := s2.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != 5 {
		t.Fatalf("migrations recorded = %d (%v)", n, err)
	}
	st, _ := os.Stat(filepath.Dir(path))
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("data dir perm = %v", st.Mode().Perm())
	}
	fst, _ := os.Stat(path)
	if fst.Mode().Perm() != 0o600 {
		t.Fatalf("db perm = %v", fst.Mode().Perm())
	}
}

func TestProjectsAndAnalysis(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	p := &domain.Project{Name: "shop", Path: "/src/shop"}
	if err := s.CreateProject(ctx, p); err != nil || p.ID == 0 {
		t.Fatal(err)
	}
	if err := s.CreateProject(ctx, &domain.Project{Name: "dup", Path: "/src/shop"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate path err = %v", err)
	}
	a := &domain.Analysis{Stack: []domain.StackItem{{Name: "Go", Kind: "language"}}, Refs: []domain.VarRef{{Name: "PORT", Kind: domain.RefReference}}}
	if err := s.SaveAnalysis(ctx, p.ID, a, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProject(ctx, p.ID)
	if err != nil || got.AnalyzedAt == nil || len(got.Stack) != 1 || got.Stale {
		t.Fatalf("%+v %v", got, err)
	}
	pid := int64(42)
	got.ActiveProfileID = &pid
	got.Name = "renamed"
	if err := s.UpdateProject(ctx, got); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStale(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetProjectByPath(ctx, "/src/shop")
	if !got.Stale || *got.ActiveProfileID != 42 || got.Name != "renamed" {
		t.Fatalf("%+v", got)
	}
	an, err := s.GetAnalysis(ctx, p.ID)
	if err != nil || len(an.Refs) != 1 {
		t.Fatalf("%+v %v", an, err)
	}
	list, _ := s.ListProjects(ctx)
	if len(list) != 1 {
		t.Fatal(list)
	}
	if err := s.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetProject(ctx, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestProfilesVarsOverridesApprovalsCascade(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	p := &domain.Project{Name: "shop", Path: "/src/shop"}
	_ = s.CreateProject(ctx, p)

	dev := &domain.Profile{ProjectID: p.ID, Name: "Dev", EnvKey: "dev", Builtin: true, Color: "blue"}
	qa := &domain.Profile{ProjectID: p.ID, Name: "QA", EnvKey: "qa", Builtin: true, Color: "violet"}
	custom := &domain.Profile{ProjectID: p.ID, Name: "Staging", EnvKey: "staging", Color: "gray"}
	for _, pr := range []*domain.Profile{custom, qa, dev} {
		if err := s.CreateProfile(ctx, pr); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateProfile(ctx, &domain.Profile{ProjectID: p.ID, Name: "Other", EnvKey: "dev", Color: "gray"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate env key err = %v", err)
	}
	profiles, _ := s.ListProfiles(ctx, p.ID)
	if len(profiles) != 3 || profiles[0].EnvKey != "dev" || profiles[1].EnvKey != "qa" || profiles[2].EnvKey != "staging" {
		t.Fatalf("order: %+v", profiles)
	}

	v := &domain.StoredProfileVariable{ProfileID: qa.ID, Name: "PORT", SealedValue: "v1:abc"}
	if err := s.UpsertProfileVar(ctx, v); err != nil || v.ID == 0 {
		t.Fatal(err)
	}
	v.SealedValue, v.Secret = "v1:def", true
	_ = s.UpsertProfileVar(ctx, v)
	got, _ := s.GetProfileVar(ctx, qa.ID, "PORT")
	if got.SealedValue != "v1:def" || !got.Secret {
		t.Fatalf("%+v", got)
	}
	pq, _ := s.GetProfile(ctx, qa.ID)
	if pq.VariableCount != 1 || pq.LinkedFiles == nil || len(pq.LinkedFiles) != 0 {
		t.Fatalf("profile = %+v", pq)
	}
	pq.LinkedFiles, pq.LinksCustomized = []string{".env", ".env.qa"}, true
	if err := s.UpdateProfile(ctx, pq); err != nil {
		t.Fatal(err)
	}
	pq, _ = s.GetProfile(ctx, qa.ID)
	if len(pq.LinkedFiles) != 2 || pq.LinkedFiles[1] != ".env.qa" || !pq.LinksCustomized {
		t.Fatalf("linked files = %+v", pq)
	}

	svc := &domain.Service{ProjectID: p.ID, Name: "orders", WorkDir: "services/orders", Command: "go run .", Port: ip(8081), PortEnv: sp("ORDERS_PORT"), Env: map[string]string{"A": "1"}, DependsOn: []string{"postgres"}, AutoDetected: true}
	if err := s.CreateService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	gs, _ := s.GetService(ctx, svc.ID)
	if *gs.Port != 8081 || *gs.PortEnv != "ORDERS_PORT" || gs.Env["A"] != "1" || gs.DependsOn[0] != "postgres" || gs.Args == nil {
		t.Fatalf("%+v", gs)
	}
	dep := &domain.Dependency{ProjectID: p.ID, Name: "postgres", Kind: "postgres", Host: "127.0.0.1", Port: 5432, StartCommand: sp("docker compose up -d postgres")}
	if err := s.CreateDependency(ctx, dep); err != nil {
		t.Fatal(err)
	}

	ov := domain.ServiceOverride{ProfileID: qa.ID, ServiceID: svc.ID, Enabled: true, Port: ip(7081), Env: map[string]string{"B": "2"}}
	if err := s.PutServiceOverride(ctx, ov); err != nil {
		t.Fatal(err)
	}
	gov, err := s.GetServiceOverride(ctx, qa.ID, svc.ID)
	if err != nil || *gov.Port != 7081 || gov.Args != nil || gov.Command != nil || gov.Env["B"] != "2" {
		t.Fatalf("%+v %v", gov, err)
	}
	ov.Args = []string{}
	_ = s.PutServiceOverride(ctx, ov)
	gov, _ = s.GetServiceOverride(ctx, qa.ID, svc.ID)
	if gov.Args == nil {
		t.Fatal("empty args override must be distinguishable from inherit")
	}
	if err := s.PutDependencyOverride(ctx, domain.DependencyOverride{ProfileID: qa.ID, DependencyID: dep.ID, Enabled: false, Host: sp("qa-db")}); err != nil {
		t.Fatal(err)
	}
	dovs, _ := s.ListDependencyOverrides(ctx, qa.ID)
	if dovs[dep.ID].Enabled || *dovs[dep.ID].Host != "qa-db" {
		t.Fatalf("%+v", dovs)
	}

	// Approvals are per hash.
	_ = s.Approve(ctx, ApprovalService, svc.ID, "hash-dev")
	_ = s.Approve(ctx, ApprovalService, svc.ID, "hash-qa")
	if ok, _ := s.IsApproved(ctx, ApprovalService, svc.ID, "hash-dev"); !ok {
		t.Fatal("expected approved")
	}
	if ok, _ := s.IsApproved(ctx, ApprovalService, svc.ID, "hash-uat"); ok {
		t.Fatal("unexpected approval")
	}
	if ok, _ := s.IsApproved(ctx, ApprovalDependency, svc.ID, "hash-dev"); ok {
		t.Fatal("kinds must be separate")
	}
	_ = s.RetainApprovals(ctx, ApprovalService, svc.ID, []string{"hash-qa"})
	if ok, _ := s.IsApproved(ctx, ApprovalService, svc.ID, "hash-dev"); ok {
		t.Fatal("retain should drop hash-dev")
	}
	_ = s.Revoke(ctx, ApprovalService, svc.ID, "hash-qa")
	if ok, _ := s.IsApproved(ctx, ApprovalService, svc.ID, "hash-qa"); ok {
		t.Fatal("revoke failed")
	}

	// Variables meta.
	_ = s.EnsureVariables(ctx, p.ID, []string{"PORT", "DB_URL"})
	b := true
	m, err := s.SaveVariableMeta(ctx, domain.VariableMeta{ProjectID: p.ID, Name: "PORT", Required: domain.RequiredRequired, Secret: &b})
	if err != nil || m.ID == 0 {
		t.Fatal(err)
	}
	metas, _ := s.ListVariableMeta(ctx, p.ID)
	if len(metas) != 2 || metas["PORT"].Required != "required" || !*metas["PORT"].Secret || metas["DB_URL"].Secret != nil {
		t.Fatalf("%+v", metas)
	}

	// Settings.
	if _, ok, _ := s.GetSettings(ctx, p.ID); ok {
		t.Fatal("no settings expected")
	}
	_ = s.PutSettings(ctx, domain.Settings{ProjectID: p.ID, ShutdownTimeoutSec: 5, StartOrder: "parallel", HealthTimeoutSec: 20, WatchFiles: true})
	st, ok, _ := s.GetSettings(ctx, p.ID)
	if !ok || st.StartOrder != "parallel" || !st.WatchFiles {
		t.Fatalf("%+v", st)
	}

	// Deleting the environment cascades its values and overrides.
	if err := s.DeleteProfile(ctx, qa.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetServiceOverride(ctx, qa.ID, svc.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("override survived: %v", err)
	}
	if vars, _ := s.ListProfileVars(ctx, qa.ID); len(vars) != 0 {
		t.Fatal("vars survived")
	}
	// Deleting the project cascades everything else.
	_ = s.Approve(ctx, ApprovalService, svc.ID, "x")
	if err := s.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetService(ctx, svc.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("service survived project delete")
	}
	if ok, _ := s.IsApproved(ctx, ApprovalService, svc.ID, "x"); ok {
		t.Fatal("approval survived project delete")
	}
}

func TestProjectRepoRoundTrip(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	p := &domain.Project{Name: "shop", Path: "/repos/shop", Repo: &domain.RepoInfo{URL: "https://github.com/acme/shop", Ref: "main", SyncedAt: at}}
	if err := s.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProject(ctx, p.ID)
	if err != nil || got.Repo == nil || got.Repo.URL != "https://github.com/acme/shop" || got.Repo.Ref != "main" || !got.Repo.SyncedAt.Equal(at) {
		t.Fatalf("repo after create = %+v (%v)", got.Repo, err)
	}
	later := at.Add(time.Hour)
	got.Repo.SyncedAt = later
	if err := s.UpdateProject(ctx, got); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetProject(ctx, p.ID)
	if !got.Repo.SyncedAt.Equal(later) {
		t.Fatalf("syncedAt after update = %v", got.Repo.SyncedAt)
	}
	plain := &domain.Project{Name: "local", Path: "/src/local"}
	if err := s.CreateProject(ctx, plain); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetProject(ctx, plain.ID); got.Repo != nil {
		t.Fatalf("plain project must have no repo, got %+v", got.Repo)
	}
}

func TestProjectUploadRoundTrip(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	p := &domain.Project{Name: "shop", Path: "/repos/shop-1", Upload: &domain.UploadInfo{Folder: "my-shop", ScannedAt: at}}
	if err := s.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProject(ctx, p.ID)
	if err != nil || got.Upload == nil || got.Upload.Folder != "my-shop" || !got.Upload.ScannedAt.Equal(at) || got.Repo != nil {
		t.Fatalf("upload after create = %+v (%v)", got.Upload, err)
	}
	got.Upload.ScannedAt = at.Add(time.Hour)
	if err := s.UpdateProject(ctx, got); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetProject(ctx, p.ID)
	if !got.Upload.ScannedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("scannedAt after update = %v", got.Upload.ScannedAt)
	}
	plain := &domain.Project{Name: "local", Path: "/src/local"}
	if err := s.CreateProject(ctx, plain); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetProject(ctx, plain.ID); got.Upload != nil {
		t.Fatalf("plain project must have no upload info, got %+v", got.Upload)
	}
}
