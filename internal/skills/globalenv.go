package skills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Global skill env keys live under this id in skill-env.json for backup
// compatibility when only one file holds secrets; skill-global-env.json is
// the primary store for Settings › Automation › Skill environment.
const GlobalSkillEnvID = "__global__"

// GlobalEnvStore keeps environment variable values that apply to every skill
// readiness check and skill_run, unless the process env or a per-skill
// override is set.
type GlobalEnvStore struct {
	path string
	mu   sync.Mutex
	m    map[string]string
}

// OpenGlobalEnvStore reads path or starts empty when missing.
func OpenGlobalEnvStore(path string) (*GlobalEnvStore, error) {
	s := &GlobalEnvStore{path: strings.TrimSpace(path), m: map[string]string{}}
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
	var raw map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return s, nil
	}
	if raw != nil {
		s.m = raw
	}
	return s, nil
}

// Names returns sorted variable names that have a stored value.
func (s *GlobalEnvStore) Names() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := range s.m {
		if strings.TrimSpace(k) != "" {
			out = append(out, k)
		}
	}
	return uniq(out)
}

// Get returns a saved value when set; otherwise "".
func (s *GlobalEnvStore) Get(name string) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		return ""
	}
	return s.m[strings.TrimSpace(name)]
}

// Set stores one variable and writes the file.
func (s *GlobalEnvStore) Set(name, value string) error {
	if s == nil {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("skills: empty variable name")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	if strings.TrimSpace(value) == "" {
		delete(s.m, name)
	} else {
		s.m[name] = value
	}
	return s.saveLocked()
}

// Delete removes one name.
func (s *GlobalEnvStore) Delete(name string) error {
	return s.Set(name, "")
}

// AppendUnset adds stored vars that higher layers did not set.
func (s *GlobalEnvStore) AppendUnset(environ []string, skip func(string) bool) []string {
	if s == nil {
		return environ
	}
	s.mu.Lock()
	vars := map[string]string{}
	for k, v := range s.m {
		vars[k] = v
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

func (s *GlobalEnvStore) saveLocked() error {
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