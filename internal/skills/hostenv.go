package skills

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// HostEnv holds cached login-shell environment and PATH for skill readiness
// and skill_run. Lookup order is documented on EnvSources.Resolve.
//
// Loading the login shell is time-bounded; PINKY_SKILLS_HOST_ENV=stub skips
// the shell and uses only process env plus usualDirs for PATH (tests).
type HostEnv struct {
	mu    sync.Mutex
	ready bool
	vars  map[string]string
	path  []string
}

var defaultHost = &HostEnv{}

// ResetHostEnv clears the cache (tests).
func ResetHostEnv() {
	defaultHost = &HostEnv{}
}

// HostEnvFor returns the package default cache.
func HostEnvFor() *HostEnv {
	return defaultHost
}

func (h *HostEnv) ensure() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ready {
		return
	}
	h.vars, h.path = loadHostEnv()
	h.ready = true
}

func (h *HostEnv) Get(name string) string {
	h.ensure()
	if h == nil || h.vars == nil {
		return ""
	}
	return strings.TrimSpace(h.vars[strings.TrimSpace(name)])
}

func (h *HostEnv) PathDirs() []string {
	h.ensure()
	if h == nil {
		return nil
	}
	return append([]string(nil), h.path...)
}

func (h *HostEnv) IsSet(name string) bool {
	return h.Get(name) != ""
}

// AppendUnset adds login-shell variables that skip(name) is false for.
func (h *HostEnv) AppendUnset(environ []string, skip func(string) bool) []string {
	h.ensure()
	if h == nil || len(h.vars) == 0 {
		return environ
	}
	out := dropKeys(environ, h.vars, skip)
	for k, v := range h.vars {
		if skip != nil && skip(k) {
			continue
		}
		out = append(out, k+"="+v)
	}
	return out
}

func loadHostEnv() (map[string]string, []string) {
	if strings.TrimSpace(os.Getenv("PINKY_SKILLS_HOST_ENV")) == "stub" {
		path := usualSkillDirs()
		hostEnvLoadDiag(true, false, false, 0, nil, path)
		return map[string]string{}, path
	}
	vars := map[string]string{}
	loginAttempted := runtime.GOOS != "windows"
	var loginMs float64
	loginOK := false
	if loginAttempted {
		start := time.Now()
		vars, loginOK = loadLoginShellVars()
		loginMs = float64(time.Since(start).Milliseconds())
	}
	path := pathFromVars(vars)
	path = append(path, filepath.SplitList(os.Getenv("PATH"))...)
	path = append(path, usualSkillDirs()...)
	path = uniqueDirs(path)
	hostEnvLoadDiag(false, loginAttempted, loginOK, loginMs, vars, path)
	return vars, path
}

func loadLoginShellVars() (map[string]string, bool) {
	vars := loginShellEnviron()
	return vars, len(vars) > 0
}

func pathFromVars(vars map[string]string) []string {
	if vars == nil {
		return nil
	}
	key := "PATH"
	if runtime.GOOS == "windows" {
		key = "Path"
	}
	if p, ok := vars[key]; ok && p != "" {
		return filepath.SplitList(p)
	}
	if p := vars["PATH"]; p != "" {
		return filepath.SplitList(p)
	}
	return nil
}

func usualSkillDirs() []string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		var dirs []string
		if a := os.Getenv("APPDATA"); a != "" {
			dirs = append(dirs, filepath.Join(a, "npm"))
		}
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			dirs = append(dirs, filepath.Join(l, "Microsoft", "WinGet", "Links"))
		}
		return append(dirs, filepath.Join(home, ".local", "bin"))
	}
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		"/opt/homebrew/bin", "/usr/local/bin",
		filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".bun", "bin"), filepath.Join(home, ".volta", "bin"),
		filepath.Join(home, ".yarn", "bin"),
		filepath.Join(home, "Library", "pnpm"), filepath.Join(home, ".cargo", "bin"),
	}
	for _, pat := range []string{
		filepath.Join(home, ".nvm", "versions", "node", "*", "bin"),
		filepath.Join(home, ".fnm", "node-versions", "*", "installation", "bin"),
	} {
		if m, _ := filepath.Glob(pat); len(m) > 0 {
			dirs = append(dirs, m[len(m)-1])
		}
	}
	return dirs
}

func uniqueDirs(dirs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// loginShellEnviron runs an interactive login shell once, with stdin closed
// and a 5 s timeout, and parses env -0 output.
func loginShellEnviron() map[string]string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
		if runtime.GOOS == "linux" {
			shell = "/bin/bash"
		}
	}
	switch filepath.Base(shell) {
	case "zsh", "bash", "fish", "sh", "ksh", "dash":
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "env -0")
	cmd.Stdin = nil
	cmd.Env = append(os.Environ(), "TERM=dumb")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return loginShellEnvironFallback(ctx, shell)
	}
	return parseEnv0(out)
}

func loginShellEnvironFallback(ctx context.Context, shell string) map[string]string {
	const mark = "__PINKY_ENV__"
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", `printf '\n'`+mark+`'\n'; env; printf '\n'`+mark+`'\n'`)
	cmd.Stdin = nil
	cmd.Env = append(os.Environ(), "TERM=dumb")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	_, after, ok := bytes.Cut(out, []byte(mark))
	if !ok {
		return nil
	}
	body, _, ok := bytes.Cut(after, []byte(mark))
	if !ok {
		return nil
	}
	vars := map[string]string{}
	for _, line := range bytes.Split(bytes.TrimSpace(body), []byte{'\n'}) {
		k, v, ok := bytes.Cut(line, []byte{'='})
		if !ok {
			continue
		}
		vars[string(k)] = string(v)
	}
	return vars
}

func parseEnv0(blob []byte) map[string]string {
	vars := map[string]string{}
	for len(blob) > 0 {
		i := bytes.IndexByte(blob, 0)
		if i < 0 {
			break
		}
		pair := blob[:i]
		blob = blob[i+1:]
		k, v, ok := bytes.Cut(pair, []byte{'='})
		if !ok || len(k) == 0 {
			continue
		}
		vars[string(k)] = string(v)
	}
	return vars
}