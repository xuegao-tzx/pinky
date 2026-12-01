package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// SetGlobalEnvStore attaches global skill env for readiness and skill_run.
func (l *Library) SetGlobalEnvStore(s *GlobalEnvStore) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.globalEnv = s
	l.mu.Unlock()
}

// SetEnvSources attaches the combined resolver (optional; built from stores
// when nil).
func (l *Library) SetEnvSources(s *EnvSources) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.envSrc = s
	l.mu.Unlock()
}

func (l *Library) envSources() *EnvSources {
	if l == nil {
		return NewEnvSources(nil, nil)
	}
	l.mu.Lock()
	src := l.envSrc
	per := l.env
	global := l.globalEnv
	l.mu.Unlock()
	if src != nil {
		return src
	}
	return NewEnvSources(per, global)
}

// SkillEnvLookup wraps a resolver with SKILL_DIR and HBCLI_BIN defaults.
func SkillEnvLookup(lib *Library, base EnvLookup) EnvLookup {
	return func(skillID, name string) string {
		if base != nil {
			if v := strings.TrimSpace(base(skillID, name)); v != "" {
				return v
			}
		}
		switch strings.TrimSpace(name) {
		case "SKILL_DIR":
			if lib != nil {
				if dir, err := lib.Dir(skillID); err == nil {
					return dir
				}
			}
		case "HBCLI_BIN":
			if p, ok := findBinary("hbcli"); ok {
				return p
			}
		}
		return ""
	}
}

func (l *Library) skillEnviron(skillID string) []string {
	if l == nil {
		return augmentPath(os.Environ())
	}
	env := l.envSources().BuildEnviron(skillID)
	if dir, err := l.Dir(skillID); err == nil && dir != "" {
		env = appendSkillDefault(env, "SKILL_DIR", dir)
	}
	if p, ok := findBinary("hbcli"); ok {
		env = appendSkillDefault(env, "HBCLI_BIN", p)
	}
	return env
}

func appendSkillDefault(environ []string, key, value string) []string {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return environ
	}
	prefix := key + "="
	for _, e := range environ {
		if strings.HasPrefix(e, prefix) && strings.TrimSpace(e[len(prefix):]) != "" {
			return environ
		}
	}
	return append(environ, prefix+value)
}

func augmentPath(environ []string) []string {
	if dir := appVenvBinDir(); dir != "" {
		environ = mergePathDirs(environ, []string{dir})
	}
	environ = mergePathDirs(environ, HostEnvFor().PathDirs())
	adbPath, err := adb.FindADB()
	if err != nil {
		if vdir := venvDir(); vdir != "" {
			environ = append(environ, "VIRTUAL_ENV="+vdir)
		}
		return environ
	}
	dir := filepath.Dir(adbPath)
	if dir == "" {
		if vdir := venvDir(); vdir != "" {
			environ = append(environ, "VIRTUAL_ENV="+vdir)
		}
		return environ
	}
	environ = mergePathDirs(environ, []string{dir})
	if vdir := venvDir(); vdir != "" {
		environ = append(environ, "VIRTUAL_ENV="+vdir)
	}
	return environ
}

func mergePathDirs(environ []string, dirs []string) []string {
	if len(dirs) == 0 {
		return environ
	}
	sep := string(os.PathListSeparator)
	var cur []string
	found := false
	for i, e := range environ {
		if after, ok := strings.CutPrefix(e, "PATH="); ok {
			cur = filepath.SplitList(after)
			found = true
			for _, d := range dirs {
				if !pathHasDir(strings.Join(cur, sep), d) {
					cur = append(cur, d)
				}
			}
			environ[i] = "PATH=" + strings.Join(cur, sep)
			break
		}
	}
	if !found {
		cur = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
		environ = append(environ, "PATH="+strings.Join(uniqueDirs(cur), sep))
	}
	return environ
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

// findBinary resolves a command name on PATH, including login-shell PATH,
// usual tool locations, and Pinky's bundled adb.
func findBinary(name string) (string, bool) {
	if err := ValidateBinName(name); err != nil {
		return "", false
	}
	if name == "adb" {
		if p, err := adb.FindADB(); err == nil {
			return p, true
		}
	}
	if p, err := skillLookPath(name); err == nil {
		return p, true
	}
	return "", false
}

func skillLookPath(name string) (string, error) {
	if p, err := execLookPath(name); err == nil {
		return p, nil
	}
	host := HostEnvFor()
	for _, dir := range host.PathDirs() {
		if p := lookInDir(dir, name); p != "" {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

func lookInDir(dir, name string) string {
	if dir == "" {
		return ""
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat", ""}
	}
	for _, ext := range exts {
		p := filepath.Join(dir, name+ext)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			if runtime.GOOS == "windows" || fi.Mode()&0o111 != 0 {
				return p
			}
		}
	}
	return ""
}

// execLookPath is exec.LookPath; kept for tests that stub if needed.
var execLookPath = exec.LookPath