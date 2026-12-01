package skills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// EnvStore keeps per-skill environment variable values the person set from
// skill readiness checks. Values are written only here, never to logs.
type EnvStore struct {
	path string
	mu   sync.Mutex
	m    map[string]map[string]string // skill id -> var name -> value
}

// OpenEnvStore reads path or starts empty when missing.
func OpenEnvStore(path string) (*EnvStore, error) {
	s := &EnvStore{path: strings.TrimSpace(path), m: map[string]map[string]string{}}
	if s.path == "" {
		return s, nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	var raw map[string]map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return s, nil
	}
	if raw != nil {
		s.m = raw
	}
	return s, nil
}

// Get returns a saved value when set; otherwise "".
func (s *EnvStore) Get(skillID, name string) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		return ""
	}
	name = strings.TrimSpace(name)
	if vars, ok := s.m[skillID]; ok {
		return vars[name]
	}
	return ""
}

// AppendUnset adds stored vars for skillID that the process env does not set.
// Prefer AppendUnsetForSkill and EnvSources.BuildEnviron for new code.
func (s *EnvStore) AppendUnset(environ []string, skillID string) []string {
	skip := func(name string) bool {
		return strings.TrimSpace(os.Getenv(name)) != ""
	}
	return s.AppendUnsetForSkill(environ, skillID, skip)
}

// AppendUnsetForSkill adds per-skill vars not skipped by skip.
func (s *EnvStore) AppendUnsetForSkill(environ []string, skillID string, skip func(string) bool) []string {
	if s == nil {
		return environ
	}
	s.mu.Lock()
	vars := map[string]string{}
	if vs := s.m[skillID]; vs != nil {
		for k, v := range vs {
			vars[k] = v
		}
	}
	s.mu.Unlock()
	if len(vars) == 0 {
		return environ
	}
	out := dropKeys(environ, vars, skip)
	for k, v := range vars {
		if skip != nil && skip(k) {
			continue
		}
		out = append(out, k+"="+v)
	}
	return out
}

func dropKeys(environ []string, vars map[string]string, skip func(string) bool) []string {
	replace := map[string]bool{}
	for k := range vars {
		if skip != nil && skip(k) {
			continue
		}
		replace[k] = true
	}
	var out []string
	for _, e := range environ {
		key, _, ok := strings.Cut(e, "=")
		if ok && replace[key] {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Names returns sorted variable names stored for one skill (no values).
func (s *EnvStore) Names(skillID string) []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	vars := s.m[strings.TrimSpace(skillID)]
	if len(vars) == 0 {
		return nil
	}
	var out []string
	for k, v := range vars {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			out = append(out, k)
		}
	}
	return uniq(out)
}

// Delete removes one per-skill variable.
func (s *EnvStore) Delete(skillID, name string) error {
	return s.Set(skillID, name, "")
}

// varStats counts skills and variable names in the store (no values).
func (s *EnvStore) varStats() (skillCount, varCount int) {
	if s == nil {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, vars := range s.m {
		if strings.TrimSpace(id) == "" || len(vars) == 0 {
			continue
		}
		skillCount++
		for name, val := range vars {
			if strings.TrimSpace(name) == "" || strings.TrimSpace(val) == "" {
				continue
			}
			varCount++
		}
	}
	return skillCount, varCount
}

// Resolve checks the process environment first, then the per-skill store.
// Full lookup (global, host) uses EnvSources.Resolve.
func (s *EnvStore) Resolve(skillID, name string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return s.Get(skillID, name)
}

// Set stores one variable for a skill and writes the file.
func (s *EnvStore) Set(skillID, name, value string) error {
	if s == nil {
		return nil
	}
	skillID = strings.TrimSpace(skillID)
	name = strings.TrimSpace(name)
	if skillID == "" || name == "" {
		return errors.New("skills: empty skill or variable name")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]map[string]string{}
	}
	vars := s.m[skillID]
	if vars == nil {
		vars = map[string]string{}
		s.m[skillID] = vars
	}
	if strings.TrimSpace(value) == "" {
		delete(vars, name)
		if len(vars) == 0 {
			delete(s.m, skillID)
		}
	} else {
		vars[name] = value
	}
	return s.saveLocked()
}

func (s *EnvStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(s.m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}