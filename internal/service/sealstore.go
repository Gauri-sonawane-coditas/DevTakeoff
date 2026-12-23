package service

import (
	"context"
	"sort"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/store"
)

// sealedPrefix marks values produced by the Sealer.
const sealedPrefix = "v1:"

// sealingStore seals service and service-override env values at rest
// (env_json); everything else passes through to the wrapped store.
type sealingStore struct {
	store.Store
	sealer Sealer
}

func (s sealingStore) sealEnv(env map[string]string) (map[string]string, error) {
	if env == nil {
		return nil, nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		sealed, err := s.sealer.Seal(v)
		if err != nil {
			return nil, err
		}
		out[k] = sealed
	}
	return out, nil
}

// openEnv decrypts env values; legacy plaintext values are returned as-is.
func (s sealingStore) openEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if strings.HasPrefix(v, sealedPrefix) {
			if pt, err := s.sealer.Open(v); err == nil {
				v = pt
			}
		}
		out[k] = v
	}
	return out
}

func (s sealingStore) ListServices(ctx context.Context, projectID int64) ([]domain.Service, error) {
	list, err := s.Store.ListServices(ctx, projectID)
	for i := range list {
		list[i].Env = s.openEnv(list[i].Env)
	}
	return list, err
}

func (s sealingStore) GetService(ctx context.Context, id int64) (domain.Service, error) {
	sv, err := s.Store.GetService(ctx, id)
	sv.Env = s.openEnv(sv.Env)
	return sv, err
}

func (s sealingStore) CreateService(ctx context.Context, sv *domain.Service) error {
	sealed, err := s.sealEnv(sv.Env)
	if err != nil {
		return err
	}
	cp := *sv
	cp.Env = sealed
	if err := s.Store.CreateService(ctx, &cp); err != nil {
		return err
	}
	cp.Env = sv.Env
	*sv = cp
	return nil
}

func (s sealingStore) UpdateService(ctx context.Context, sv domain.Service) error {
	sealed, err := s.sealEnv(sv.Env)
	if err != nil {
		return err
	}
	sv.Env = sealed
	return s.Store.UpdateService(ctx, sv)
}

func (s sealingStore) ListServiceOverrides(ctx context.Context, profileID int64) (map[int64]domain.ServiceOverride, error) {
	m, err := s.Store.ListServiceOverrides(ctx, profileID)
	for k, o := range m {
		o.Env = s.openEnv(o.Env)
		m[k] = o
	}
	return m, err
}

func (s sealingStore) GetServiceOverride(ctx context.Context, profileID, serviceID int64) (domain.ServiceOverride, error) {
	o, err := s.Store.GetServiceOverride(ctx, profileID, serviceID)
	o.Env = s.openEnv(o.Env)
	return o, err
}

func (s sealingStore) PutServiceOverride(ctx context.Context, o domain.ServiceOverride) error {
	sealed, err := s.sealEnv(o.Env)
	if err != nil {
		return err
	}
	o.Env = sealed
	return s.Store.PutServiceOverride(ctx, o)
}

// maskEnv returns a copy of env with secret-looking values replaced by
// domain.MaskedValue, plus the sorted masked keys.
func maskEnv(env map[string]string) (map[string]string, []string) {
	if env == nil {
		return nil, nil
	}
	out := make(map[string]string, len(env))
	var masked []string
	for k, v := range env {
		if domain.IsSecretName(k) {
			v = domain.MaskedValue
			masked = append(masked, k)
		} else {
			v = domain.MaskURLPasswords(v)
		}
		out[k] = v
	}
	sort.Strings(masked)
	return out, masked
}

func maskService(sv *domain.Service) {
	sv.Env, sv.EnvMasked = maskEnv(sv.Env)
}

func maskOverride(o *domain.ServiceOverride) {
	o.Env, o.EnvMasked = maskEnv(o.Env)
}

// keepMasked restores existing values for secret-looking keys whose
// incoming value is the mask, and for URLs whose password comes back masked
// (a round-tripped response).
func keepMasked(in, existing map[string]string) {
	for k, v := range in {
		if old, ok := existing[k]; ok && v != old && v == domain.MaskURLPasswords(old) {
			in[k] = old
			continue
		}
		if v == domain.MaskedValue && domain.IsSecretName(k) {
			if old, ok := existing[k]; ok {
				in[k] = old
			} else {
				delete(in, k)
			}
		}
	}
}

// envSecrets returns the values of secret-looking env keys (for log redaction).
func envSecrets(env map[string]string) []string {
	var out []string
	for k, v := range env {
		if domain.IsSecretName(k) && v != "" {
			out = append(out, v)
		}
	}
	return out
}

// RawServiceEnvForTest returns a service's stored env merged with its
// override in profileID, unmasked. Test helper; not exposed over HTTP.
func (s *Service) RawServiceEnvForTest(ctx context.Context, serviceID, profileID int64) (map[string]string, error) {
	sv, err := s.store.GetService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, v := range sv.Env {
		out[k] = v
	}
	if o, err := s.store.GetServiceOverride(ctx, profileID, serviceID); err == nil {
		for k, v := range o.Env {
			out[k] = v
		}
	}
	return out, nil
}
