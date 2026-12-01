package skills

import (
	"context"
	"encoding/json"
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
	FixSetEnv       = "set_env"
	FixCopyInstall  = "copy_install"
	FixRunInstall   = "run_install"
	FixRecheck      = "recheck"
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
	req.Bins = append(req.Bins, splitCSV(frontValue(body, "requires_bins"))...)
	req.Bins = append(req.Bins, splitCSV(frontValue(body, "requires-bins"))...)
	req.Env = append(req.Env, splitCSV(frontValue(body, "requires_env"))...)
	req.Env = append(req.Env, splitCSV(frontValue(body, "requires-env"))...)
	req.Pip = append(req.Pip, splitCSV(frontValue(body, "requires_pip"))...)
	req.Pip = append(req.Pip, splitCSV(frontValue(body, "requires-pip"))...)
	if v := frontValue(body, "requires_python"); strings.EqualFold(v, "true") || v == "1" {
		req.NeedsPy = true
	}
	req.Files = append(req.Files, splitCSV(frontValue(body, "requires_files"))...)
	heur := heuristicRequirements(body)
	if len(req.Bins) == 0 {
		req.Bins = append(req.Bins, heur.Bins...)
	}
	if len(req.Env) == 0 {
		req.Env = append(req.Env, heur.Env...)
	}
	if len(req.Pip) == 0 {
		req.Pip = append(req.Pip, heur.Pip...)
	}
	if !req.NeedsPy {
		req.NeedsPy = heur.NeedsPy
	}
	if len(req.Files) == 0 {
		req.Files = append(req.Files, heur.Files...)
	}
	req.Bins = uniq(req.Bins)
	req.Env = uniq(req.Env)
	req.Pip = uniq(req.Pip)
	req.Files = uniq(req.Files)
	return req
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
	pipInstallRE = regexp.MustCompile(`(?i)\bpip(?:3)?\s+install\b[^\n]*\b([a-zA-Z0-9_.-]+)`)
	refPathRE    = regexp.MustCompile(`(?m)(?:^|\s)([\w./-]+\.(?:md|yaml|yml|json|sh|py|js|ts|txt))\b`)
)

func missingReferences(dir, body string) []string {
	seen := map[string]bool{}
	var miss []string
	for _, m := range refPathRE.FindAllStringSubmatch(body, -1) {
		if len(m) < 2 {
			continue
		}
		rel := filepath.Clean(m[1])
		if strings.HasPrefix(rel, "..") || seen[rel] {
			continue
		}
		seen[rel] = true
		full := filepath.Join(dir, rel)
		if _, err := os.Stat(full); err != nil {
			miss = append(miss, rel)
		}
	}
	return miss
}

func heuristicRequirements(body string) SkillRequirements {
	var req SkillRequirements
	low := strings.ToLower(body)
	if strings.Contains(low, "python") || strings.Contains(low, "pip install") || strings.Contains(low, ".py") {
		req.NeedsPy = true
	}
	for _, m := range envNameRE.FindAllStringSubmatch(body, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if name != "" {
			req.Env = append(req.Env, name)
		}
	}
	for _, m := range pipInstallRE.FindAllStringSubmatch(body, -1) {
		if len(m) > 1 && m[1] != "" {
			req.Pip = append(req.Pip, m[1])
		}
	}
	for _, word := range []string{"ffmpeg", "node", "npm", "adb", "git", "docker", "uv"} {
		if strings.Contains(low, word) {
			req.Bins = append(req.Bins, word)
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
	// Strip markdown fences if present.
	jsonText = strings.TrimPrefix(jsonText, "```json")
	jsonText = strings.TrimPrefix(jsonText, "```")
	jsonText = strings.TrimSuffix(jsonText, "```")
	jsonText = strings.TrimSpace(jsonText)
	var ext struct {
		Bins []string `json:"bins"`
		Env  []string `json:"env"`
		Pip  []string `json:"pip"`
		Python bool   `json:"python"`
		Files []string `json:"files"`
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
	return req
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
		if py := findPython(); py == "" {
			blockers = append(blockers, CheckBlocker{
				Kind: "python", Name: "python3",
				Detail: "Python is not on PATH",
				Fix:    FixCopyInstall,
			})
		}
	}
	for _, b := range req.Bins {
		if b == "python" || b == "python3" {
			if findPython() == "" {
				blockers = append(blockers, CheckBlocker{Kind: "bin", Name: b, Detail: "not found on PATH", Fix: FixCopyInstall})
			}
			continue
		}
		if _, err := exec.LookPath(b); err != nil {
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
		if py == "" {
			blockers = append(blockers, CheckBlocker{Kind: "pip", Name: pkg, Detail: "install Python first", Fix: FixCopyInstall})
			continue
		}
		if !pipHas(py, pkg) {
			blockers = append(blockers, CheckBlocker{
				Kind: "pip", Name: pkg, Detail: "Python package not installed",
				Fix:  FixRunInstall,
			})
		}
	}
	// Referenced skill files still required for execution.
	if refs := missingReferences(sk.Dir, body); len(refs) > 0 {
		for _, r := range refs {
			blockers = append(blockers, CheckBlocker{Kind: "file", Name: r, Detail: "referenced file missing", Fix: FixRecheck})
		}
	}
	if len(blockers) == 0 && req.Inferred {
		notes = append(notes, "some requirements were inferred from the skill text")
	}
	return blockers, notes
}

func findPython() string {
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func pipHas(py, pkg string) bool {
	importName := pkg
	if i := strings.Index(importName, "["); i >= 0 {
		importName = importName[:i]
	}
	importName = strings.ReplaceAll(importName, "-", "_")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-c", "import "+importName)
	return cmd.Run() == nil
}

// PythonInstallHint returns copyable guidance when Python is missing.
func PythonInstallHint() string {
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
	py := findPython()
	if py == "" {
		return "python3 -m pip install --user " + pkg
	}
	return py + " -m pip install --user " + pkg
}

// RunPipInstall runs a user-confirmed pip install for one package.
func RunPipInstall(ctx context.Context, pkg string) error {
	py := findPython()
	if py == "" {
		return fmt.Errorf("skills: python not on PATH")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, py, "-m", "pip", "install", "--user", pkg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("skills: pip install %s: %w: %s", pkg, err, strings.TrimSpace(string(out)))
	}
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