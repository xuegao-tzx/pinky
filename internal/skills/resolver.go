package skills

import (
	"os"
	"strings"
)

// EnvSources resolves environment variables for readiness and skill_run.
//
// Lookup order (first non-empty wins):
//  1. Non-empty process environment (os.Getenv)
//  2. Per-skill value in skill-env.json (Settings repair or skill-specific)
//  3. Global skill env from skill-global-env.json (Settings › Automation)
//  4. Login-shell / host environment (cached)
type EnvSources struct {
	PerSkill *EnvStore
	Global   *GlobalEnvStore
	Host     *HostEnv
}

// NewEnvSources builds the resolver used by the app.
func NewEnvSources(perSkill *EnvStore, global *GlobalEnvStore) *EnvSources {
	h := HostEnvFor()
	if h == nil {
		h = &HostEnv{}
	}
	return &EnvSources{PerSkill: perSkill, Global: global, Host: h}
}

// Resolve returns the value for name on skillID.
func (s *EnvSources) Resolve(skillID, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	if s != nil && s.PerSkill != nil {
		if v := strings.TrimSpace(s.PerSkill.Get(skillID, name)); v != "" {
			return v
		}
	}
	if s != nil && s.Global != nil {
		if v := strings.TrimSpace(s.Global.Get(name)); v != "" {
			return v
		}
	}
	if s != nil && s.Host != nil {
		if v := s.Host.Get(name); v != "" {
			return v
		}
	}
	return ""
}

// Lookup is the EnvLookup callback for ProbeReadiness.
func (s *EnvSources) Lookup(skillID, name string) string {
	return s.Resolve(skillID, name)
}

// HostHas reports whether the login shell has name set (without revealing the value).
func (s *EnvSources) HostHas(name string) bool {
	if s == nil || s.Host == nil {
		return false
	}
	return s.Host.IsSet(name)
}

// BuildEnviron builds the environment for skill_run for skillID.
func (s *EnvSources) BuildEnviron(skillID string) []string {
	env := append([]string(nil), os.Environ()...)
	skip := func(name string) bool {
		return strings.TrimSpace(os.Getenv(name)) != ""
	}
	if s.Host != nil {
		env = s.Host.AppendUnset(env, skip)
	}
	if s.Global != nil {
		env = s.Global.AppendUnset(env, skip)
	}
	if s.PerSkill != nil {
		env = s.PerSkill.AppendUnsetForSkill(env, skillID, skip)
	}
	return augmentPath(env)
}