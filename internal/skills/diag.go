package skills

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
)

var diagLogger atomic.Pointer[slog.Logger]

// SetLogger receives skill readiness and host-environment diagnostics.
// It must never log secret values, only names and yes/no presence.
func SetLogger(l *slog.Logger) {
	diagLogger.Store(l)
}

func diagLog() *slog.Logger {
	if l := diagLogger.Load(); l != nil {
		return l
	}
	return slog.New(slog.DiscardHandler)
}

// trackedHostKeys are logged as present yes/no in host and process env.
var trackedHostKeys = []string{"HELLO_ACCESS_KEY", "ACCESS_KEY", "HBCLI_TOKEN"}

func keyPresence(prefix string, attrs map[string]string) []any {
	out := make([]any, 0, len(trackedHostKeys)*2)
	for _, k := range trackedHostKeys {
		v := strings.TrimSpace(attrs[k])
		out = append(out, prefix+k, yesNo(v != ""))
	}
	return out
}

func yesNo(ok bool) string {
	if ok {
		return "yes"
	}
	return "no"
}

func homeLocalBin() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin")
}

func pathHasLocalBin(pathList string) bool {
	if pathList == "" {
		return false
	}
	target := homeLocalBin()
	for _, p := range filepath.SplitList(pathList) {
		if sameDir(p, target) {
			return true
		}
	}
	return false
}

func hostEnvLoadDiag(stub, loginAttempted, loginOK bool, loginMs float64, vars map[string]string, pathDirs []string) {
	l := diagLog()
	if stub {
		l.Info("host env loaded",
			"mode", "stub",
			"path_dir_count", len(pathDirs),
			"path_has_local_bin", pathHasDirInDirs(pathDirs, homeLocalBin()),
		)
		return
	}
	pathFromShell := ""
	if vars != nil {
		key := "PATH"
		if runtime.GOOS == "windows" {
			key = "Path"
		}
		pathFromShell = vars[key]
		if pathFromShell == "" {
			pathFromShell = vars["PATH"]
		}
	}
	args := []any{
		"login_shell_attempted", loginAttempted,
		"login_shell_ok", loginOK,
		"login_shell_ms", loginMs,
		"host_var_count", len(vars),
		"process_path", os.Getenv("PATH"),
		"process_path_has_local_bin", pathHasLocalBin(os.Getenv("PATH")),
		"path_dir_count", len(pathDirs),
		"path_has_local_bin", pathHasDirInDirs(pathDirs, homeLocalBin()),
	}
	if pathFromShell != "" {
		args = append(args, "login_shell_path", pathFromShell, "login_shell_path_has_local_bin", pathHasLocalBin(pathFromShell))
	}
	proc := map[string]string{}
	for _, e := range os.Environ() {
		k, v, ok := strings.Cut(e, "=")
		if ok {
			proc[k] = v
		}
	}
	args = append(args, keyPresence("process_", proc)...)
	if vars != nil {
		args = append(args, keyPresence("host_", vars)...)
	}
	l.Info("host env loaded", args...)
}

func pathHasDirInDirs(dirs []string, target string) bool {
	for _, d := range dirs {
		if sameDir(d, target) {
			return true
		}
	}
	return false
}

// LogSkillRunEnv records whether a skill_run child can see host PATH and
// tracked keys. Values are never written.
func LogSkillRunEnv(skillID string, environ []string) {
	vals := map[string]string{}
	path := ""
	for _, e := range environ {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		vals[k] = v
		if k == "PATH" || k == "Path" {
			path = v
		}
	}
	args := []any{
		"skill", skillID,
		"env_count", len(environ),
		"path_has_local_bin", pathHasLocalBin(path),
		"virtual_env", yesNo(strings.TrimSpace(vals["VIRTUAL_ENV"]) != ""),
		"skill_dir", yesNo(strings.TrimSpace(vals["SKILL_DIR"]) != ""),
		"hbcli_bin", yesNo(strings.TrimSpace(vals["HBCLI_BIN"]) != ""),
	}
	args = append(args, keyPresence("run_", vals)...)
	diagLog().Info("skill run env", args...)
}

func logSkillRunEnv(skillID string, environ []string) {
	LogSkillRunEnv(skillID, environ)
}

// LogEnvSources records configured env layers before a skill check (names only).
func LogEnvSources(src *EnvSources) {
	if src == nil {
		return
	}
	// Warm login-shell cache so host env lines appear before per-skill work.
	_ = HostEnvFor().PathDirs()

	l := diagLog()
	var globalNames []string
	if src.Global != nil {
		globalNames = src.Global.Names()
	}
	skillIDs, perSkillVars := 0, 0
	if src.PerSkill != nil {
		skillIDs, perSkillVars = src.PerSkill.varStats()
	}
	l.Info("skill env merge",
		"global_var_names", globalNames,
		"per_skill_ids", skillIDs,
		"per_skill_var_count", perSkillVars,
	)
}

// LogSkillCheckStart marks the beginning of a readiness run.
func LogSkillCheckStart(scope string, modelEnabled bool, skillCount int) {
	model := "skipped"
	if modelEnabled {
		model = "used"
	}
	diagLog().Info("skill check start",
		"scope", scope,
		"model", model,
		"skill_count", skillCount,
	)
}

// LogSkillCheckEnd records the report summary and each blocker (kind + name only).
func LogSkillCheckEnd(scope string, rep CheckReport, err error) {
	l := diagLog()
	if err != nil {
		l.Info("skill check end",
			"scope", scope,
			"model", rep.Model,
			"err", err.Error(),
		)
		return
	}
	ready, blocked, failed := 0, 0, 0
	for _, it := range rep.Items {
		switch NormalizeCheckStatus(it.Status) {
		case CheckReady:
			ready++
		case CheckFailed:
			failed++
		default:
			blocked++
		}
	}
	l.Info("skill check end",
		"scope", scope,
		"model", rep.Model,
		"ready", ready,
		"blocked", blocked,
		"failed", failed,
		"summary", rep.Summary,
	)
	for _, it := range rep.Items {
		if NormalizeCheckStatus(it.Status) != CheckBlocked {
			continue
		}
		for _, b := range it.Blockers {
			kind := strings.TrimSpace(b.Kind)
			if kind == "" {
				kind = "unknown"
			}
			name := strings.TrimSpace(b.Name)
			if name == "" {
				name = "_"
			}
			l.Info("skill check blocker",
				"scope", scope,
				"skill", it.ID,
				"kind", kind,
				"name", name,
			)
		}
	}
}
