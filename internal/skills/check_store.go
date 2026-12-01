package skills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CheckStore keeps the last skill self-check on disk.
type CheckStore struct {
	path string
	mu   sync.Mutex
	last CheckReport
}

// OpenCheckStore reads path, or starts empty when missing.
func OpenCheckStore(path string) (*CheckStore, error) {
	s := &CheckStore{path: strings.TrimSpace(path)}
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
	var rep CheckReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return s, nil
	}
	s.last = rep
	return s, nil
}

// Last returns the saved report when it has items.
func (s *CheckStore) Last() CheckReport {
	if s == nil {
		return CheckReport{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Save stores rep and writes the file.
func (s *CheckStore) Save(rep CheckReport) error {
	if s == nil {
		return nil
	}
	if rep.At.IsZero() {
		rep.At = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = rep
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(rep, "", "  ")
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