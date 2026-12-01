package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Readiness outcomes (also persisted in skill-check.json).
const (
	CheckReady   = "ready"
	CheckBlocked = "blocked"
	// CheckFailed is declared in check.go
)

// Fix kinds the UI understands for interactive repair.
const (
	FixSetEnv      = "set_env"
	FixCopyInstall = "copy_install"
	FixRunInstall  = "run_install"
	FixRecheck     = "recheck"
)

// CheckBlocker is one missing runtime requirement.
type CheckBlocker struct {
	Kind   string `json:"kind"` // bin, env, pip, python, file
	Name   string `json:"name"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// SkillRequirements lists what a skill needs to run on this machine.
type SkillRequirements struct {
	Bins     []string
	Env      []string
	Pip      []string
	NeedsPy  bool
	Files    []string
	Inferred bool // model or heuristics filled gaps
}

// EnvLookup resolves env vars for readiness (process env, then store).
type EnvLookup func(skillID, name string) string

// ParseRequirements reads declared needs from front matter and conservative
// heuristics in SKILL.md. It never judges writing quality.
func ParseRequirements(body string) SkillRequirements {
	var req SkillRequirements
	declared := SkillRequirements{
		Bins:    splitCSV(frontValue(body, "requires_bins")),
		Env:     splitCSV(frontValue(body, "requires_env")),
		Pip:     splitCSV(frontValue(body, "requires_pip")),
		Files:   splitCSV(frontValue(body, "requires_files")),
		NeedsPy: strings.EqualFold(frontValue(body, "requires_python"), "true") || frontValue(body, "requires_python") == "1",
	}
	declared.Bins = append(declared.Bins, splitCSV(frontValue(body, "requires-bins"))...)
	declared.Env = append(declared.Env, splitCSV(frontValue(body, "requires-env"))...)
	declared.Pip = append(declared.Pip, splitCSV(frontValue(body, "requires-pip"))...)

	req = declared
	heur := heuristicRequirements(body, declared)
	if len(req.Bins) == 0 {
		req.Bins = heur.Bins
	}
	if len(req.Env) == 0 {
		req.Env = heur.Env
	}
	if len(req.Pip) == 0 {
		req.Pip = heur.Pip
	}
	if !req.NeedsPy {
		req.NeedsPy = heur.NeedsPy
	}
	if len(req.Files) == 0 {
		req.Files = heur.Files
	}
	req = sanitizeRequirements(req)
	return req
}

func sanitizeRequirements(req SkillRequirements) SkillRequirements {
	var bins, pip []string
	for _, b := range req.Bins {
		if ValidateBinName(b) == nil {
			bins = append(bins, b)
		}
	}
	for _, p := range req.Pip {
		if ValidatePipPackage(p) == nil {
			pip = append(pip, p)
		}
	}
	req.Bins = uniq(bins)
	req.Env = uniq(req.Env)
	req.Pip = uniq(pip)
	req.Files = uniq(validRequiredFiles(req.Files))
	return req
}

func validRequiredFiles(files []string) []string {
	var out []string
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" || strings.HasPrefix(f, "/") || strings.Contains(f, "://") {
			continue
		}
		if strings.Contains(f, "..") {
			continue
		}
		// Globs and template paths (L3-{id}.md, registry/*.json) are examples, not files that must exist before a run.
		if strings.ContainsAny(f, "*?{}") {
			continue
		}
		out = append(out, f)
	}
	return out
}

func frontValue(body, key string) string {
	if !strings.HasPrefix(body, "---\n") {
		return ""
	}
	rest := body[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return ""
	}
	prefix := key + ":"
	for _, line := range strings.Split(rest[:end], "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		return strings.Trim(strings.TrimSpace(line[len(prefix):]), `"'`)
	}
	return ""
}

func splitCSV(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

var (
	envNameRE    = regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)\}|\$([A-Z][A-Z0-9_]*)`)
	pipInstallRE = regexp.MustCompile(`(?i)\bpip(?:3)?\s+install(?:\s+-[^\s]+)*\s+([A-Za-z0-9][A-Za-z0-9._-]*)`)
	pyInvokeRE   = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(python3?)\s+(?:-m\s+\w+|-c\s+|[\w./-]*\.py\b)`)
	pyShebangRE  = regexp.MustCompile(`(?m)^#!.*\bpython(?:3)?\b`)
	gitCmdRE     = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(git)\s+(?:clone|pull|push|fetch|checkout|status|diff|log|add|commit|rev-parse)\b`)
	adbCmdRE     = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(adb)\s+[\w-]+`)
	npmCmdRE     = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(npm)\s+(?:install|run|ci|exec)\b`)
	nodeCmdRE    = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(node)\s+[\w./-]+\.(?:js|mjs|cjs)\b`)
	dockerCmdRE  = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(docker)\s+(?:run|build|compose)\b`)
	uvCmdRE      = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(uv)\s+(?:run|pip|sync)\b`)
	ffmpegCmdRE  = regexp.MustCompile(`(?i)(?:^|[\s` + "`" + `'"$])(ffmpeg)\s+`)
)

// shellRuntimeEnv are script locals and process defaults, not credentials
// a skill must be given before it can run.
var shellRuntimeEnv = map[string]bool{
	"RK": true, "ROOT": true, "FOUND": true, "SERVICE": true,
	"TARGET_DIR": true, "SKILL_DIR": true, "SKILL_HOOKS_DIR": true,
	"SKILL_STEERING_DIR": true, "TMPDIR": true, "PATH": true, "HOME": true,
	"USER": true, "PWD": true, "SHELL": true, "OLDPWD": true, "SHLVL": true,
	"TERM": true, "LANG": true, "LC_ALL": true, "IFS": true, "HOSTNAME": true,
}

// heuristicEnvName keeps credential-like names found in skill text.
// Shell locals ($RK, $ROOT) and SKILL_* paths are filled when the command runs.
func heuristicEnvName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || shellRuntimeEnv[name] || strings.HasPrefix(name, "SKILL_") {
		return false
	}
	switch {
	case strings.Contains(name, "TOKEN"),
		strings.Contains(name, "SECRET"),
		strings.Contains(name, "PASSWORD"),
		strings.Contains(name, "PASSWD"),
		strings.HasSuffix(name, "_KEY"),
		strings.Contains(name, "ACCESS_KEY"),
		strings.HasSuffix(name, "_ENV"),
		strings.Contains(name, "PROXY"),
		strings.Contains(name, "CERT"),
		strings.Contains(name, "REGISTRY"):
		return true
	default:
		return false
	}
}

func heuristicRequirements(body string, declared SkillRequirements) SkillRequirements {
	var req SkillRequirements
	if len(declared.Bins) == 0 {
		addBin := func(re *regexp.Regexp, name string) {
			if re.MatchString(body) {
				req.Bins = append(req.Bins, name)
			}
		}
		addBin(gitCmdRE, "git")
		addBin(adbCmdRE, "adb")
		addBin(npmCmdRE, "npm")
		addBin(nodeCmdRE, "node")
		addBin(dockerCmdRE, "docker")
		addBin(uvCmdRE, "uv")
		addBin(ffmpegCmdRE, "ffmpeg")
	}
	if len(declared.Env) == 0 {
		for _, m := range envNameRE.FindAllStringSubmatch(body, -1) {
			name := m[1]
			if name == "" {
				name = m[2]
			}
			if heuristicEnvName(name) {
				req.Env = append(req.Env, name)
			}
		}
	}
	if len(declared.Pip) == 0 {
		for _, m := range pipInstallRE.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 && ValidatePipPackage(m[1]) == nil {
				req.Pip = append(req.Pip, m[1])
			}
		}
	}
	if !declared.NeedsPy {
		if pyInvokeRE.MatchString(body) || pyShebangRE.MatchString(body) || len(req.Pip) > 0 {
			req.NeedsPy = true
		}
	}
	return req
}

// MergeRequirementsJSON merges model-extracted requirements (JSON) into req.
func MergeRequirementsJSON(req SkillRequirements, jsonText string) SkillRequirements {
	jsonText = strings.TrimSpace(jsonText)
	if jsonText == "" {
		return req
	}
	jsonText = strings.TrimPrefix(jsonText, "```json")
	jsonText = strings.TrimPrefix(jsonText, "```")
	jsonText = strings.TrimSuffix(jsonText, "```")
	jsonText = strings.TrimSpace(jsonText)
	var ext struct {
		Bins   []string `json:"bins"`
		Env    []string `json:"env"`
		Pip    []string `json:"pip"`
		Python bool     `json:"python"`
		Files  []string `json:"files"`
	}
	if err := json.Unmarshal([]byte(jsonText), &ext); err != nil {
		return req
	}
	req.Bins = uniq(append(req.Bins, ext.Bins...))
	req.Env = uniq(append(req.Env, ext.Env...))
	req.Pip = uniq(append(req.Pip, ext.Pip...))
	req.Files = uniq(append(req.Files, ext.Files...))
	if ext.Python {
		req.NeedsPy = true
	}
	req.Inferred = true
	return sanitizeRequirements(req)
}

// ProbeReadiness checks requirements on this machine. env resolves stored skill env.
func ProbeReadiness(skillID string, sk Skill, body string, req SkillRequirements, env EnvLookup) (blockers []CheckBlocker, notes []string) {
	if sk.Dir == "" {
		return []CheckBlocker{{Kind: "file", Name: "skill", Detail: "skill has no folder on disk", Fix: FixRecheck}}, nil
	}
	skillPath := filepath.Join(sk.Dir, "SKILL.md")
	if _, err := os.Stat(skillPath); err != nil {
		return []CheckBlocker{{Kind: "file", Name: "SKILL.md", Detail: "SKILL.md missing or unreadable", Fix: FixRecheck}}, nil
	}
	for _, rel := range req.Files {
		full := filepath.Join(sk.Dir, rel)
		if _, err := os.Stat(full); err != nil {
			blockers = append(blockers, CheckBlocker{Kind: "file", Name: rel, Detail: "required file not found", Fix: FixRecheck})
		}
	}
	if req.NeedsPy {
		if findPython() == "" && pythonDataDir != "" {
			_ = EnsureAppVenv(context.Background())
		}
		if py := findPython(); py == "" {
			blockers = append(blockers, CheckBlocker{
				Kind: "python", Name: "python3",
				Detail: "Python is not on PATH",
				Fix:    FixCopyInstall,
			})
		}
	}
	for _, b := range req.Bins {
		if ValidateBinName(b) != nil {
			blockers = append(blockers, CheckBlocker{Kind: "bin", Name: b, Detail: "invalid binary name", Fix: FixRecheck})
			continue
		}
		if b == "python" || b == "python3" {
			if findPython() == "" {
				blockers = append(blockers, CheckBlocker{Kind: "bin", Name: b, Detail: "not found on PATH", Fix: FixCopyInstall})
			}
			continue
		}
		if _, ok := findBinary(b); !ok {
			blockers = append(blockers, CheckBlocker{Kind: "bin", Name: b, Detail: "not found on PATH", Fix: FixCopyInstall})
		}
	}
	for _, name := range req.Env {
		val := ""
		if env != nil {
			val = env(skillID, name)
		} else {
			val = os.Getenv(name)
		}
		if val == "" {
			blockers = append(blockers, CheckBlocker{Kind: "env", Name: name, Detail: "environment variable is not set", Fix: FixSetEnv})
		}
	}
	py := findPython()
	for _, pkg := range req.Pip {
		if pkg == "requirements.txt" {
			reqFile := filepath.Join(sk.Dir, "requirements.txt")
			if _, err := os.Stat(reqFile); err != nil {
				blockers = append(blockers, CheckBlocker{Kind: "file", Name: "requirements.txt", Detail: "required file not found", Fix: FixRecheck})
				continue
			}
			if py == "" {
				blockers = append(blockers, CheckBlocker{Kind: "pip", Name: pkg, Detail: "install Python first", Fix: FixCopyInstall})
				continue
			}
			if !pipRequirementsInstalled(skillID, sk.Dir) {
				blockers = append(blockers, CheckBlocker{
					Kind: "pip", Name: pkg, Detail: "Python requirements not installed",
					Fix: FixRunInstall,
				})
			}
			continue
		}
		if err := ValidatePipPackage(pkg); err != nil {
			blockers = append(blockers, CheckBlocker{Kind: "pip", Name: pkg, Detail: "invalid package name", Fix: FixRecheck})
			continue
		}
		if py == "" {
			blockers = append(blockers, CheckBlocker{Kind: "pip", Name: pkg, Detail: "install Python first", Fix: FixCopyInstall})
			continue
		}
		if !pipHas(py, pkg) {
			blockers = append(blockers, CheckBlocker{
				Kind: "pip", Name: pkg, Detail: "Python package not installed",
				Fix: FixRunInstall,
			})
		}
	}
	if len(blockers) == 0 && req.Inferred {
		notes = append(notes, "some requirements were inferred from the skill text")
	}
	return blockers, notes
}

func findPython() string {
	if py := appPythonPath(); py != "" {
		return py
	}
	for _, name := range []string{"python3", "python"} {
		if p, err := skillLookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func pipHas(py, pkg string) bool {
	importName, err := PyImportName(pkg)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-c", "import "+importName)
	return cmd.Run() == nil
}

// PythonInstallHint returns copyable guidance when Python is missing.
func PythonInstallHint() string {
	if pythonDataDir != "" {
		if err := EnsureAppVenv(context.Background()); err == nil && appPythonPath() != "" {
			return "Pinky can use its own Python environment. Run skill readiness again to create or refresh it."
		}
	}
	switch runtime.GOOS {
	case "darwin":
		return "Install Python 3 from https://www.python.org/downloads/ or run: brew install python"
	case "windows":
		return "Install Python 3 from https://www.python.org/downloads/ and enable “Add to PATH”"
	default:
		return "Install Python 3 with your package manager, e.g. sudo apt install python3 python3-pip"
	}
}

// PipInstallCommand builds the command the person can confirm to install a package.
func PipInstallCommand(pkg string) string {
	if pkg == "requirements.txt" {
		if py := appPythonPath(); py != "" {
			return py + " -m pip install -r requirements.txt"
		}
		return "python3 -m pip install -r requirements.txt"
	}
	if ValidatePipPackage(pkg) != nil {
		return ""
	}
	py := findPython()
	if py == "" {
		return "python3 -m pip install " + pkg
	}
	return py + " -m pip install " + pkg
}

// RunPipInstall runs a user-confirmed pip install for one package into the app venv when configured.
func RunPipInstall(ctx context.Context, pkg string) error {
	if pkg == "requirements.txt" {
		return errors.New("skills: use RunPipInstallRequirements for requirements.txt")
	}
	if err := ValidatePipPackage(pkg); err != nil {
		return err
	}
	if pythonDataDir != "" {
		args, err := venvPipArgs("install", pkg)
		if err != nil {
			return err
		}
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Env = augmentPath(os.Environ())
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("skills: pip install %s: %w", pkg, err)
		}
		_ = out
		return nil
	}
	py := findPython()
	if py == "" {
		return fmt.Errorf("skills: python not on PATH")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, py, "-m", "pip", "install", pkg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("skills: pip install %s: %w", pkg, err)
	}
	_ = out
	return nil
}

// NormalizeCheckStatus maps legacy persisted statuses to readiness names.
func NormalizeCheckStatus(s string) string {
	switch s {
	case CheckPass:
		return CheckReady
	case CheckIssues:
		return CheckBlocked
	case CheckReady, CheckBlocked, CheckFailed:
		return s
	default:
		return s
	}
}
