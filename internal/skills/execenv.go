package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/DIYgod/pinky/internal/driver/android/adb"
)

// SetEnvStore attaches the store used by readiness and skill_run.
func (l *Library) SetEnvStore(s *EnvStore) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.env = s
	l.mu.Unlock()
}

func (l *Library) skillEnviron(skillID string) []string {
	env := append([]string(nil), os.Environ()...)
	if l != nil && l.env != nil {
		env = l.env.AppendUnset(env, skillID)
	}
	return augmentPath(env)
}

func augmentPath(environ []string) []string {
	adbPath, err := adb.FindADB()
	if err != nil {
		return environ
	}
	dir := filepath.Dir(adbPath)
	if dir == "" {
		return environ
	}
	for i, e := range environ {
		if after, ok := strings.CutPrefix(e, "PATH="); ok {
			if !pathHasDir(after, dir) {
				environ[i] = "PATH=" + dir + string(os.PathListSeparator) + after
			}
			return environ
		}
	}
	return append(environ, "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func pathHasDir(pathList, dir string) bool {
	for _, p := range filepath.SplitList(pathList) {
		if sameDir(p, dir) {
			return true
		}
	}
	return false
}

func sameDir(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return aa == bb
}

// findBinary resolves a command name on PATH, including Pinky's bundled adb.
func findBinary(name string) (string, bool) {
	if err := ValidateBinName(name); err != nil {
		return "", false
	}
	if name == "adb" {
		if p, err := adb.FindADB(); err == nil {
			return p, true
		}
	}
	p, err := execLookPath(name)
	return p, err == nil
}

// execLookPath is exec.LookPath; kept for tests that stub if needed.
var execLookPath = exec.LookPath