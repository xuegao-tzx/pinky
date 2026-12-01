package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Repair action kinds the model may propose (never run arbitrary shell).
const (
	RepairMessage      = "message"
	RepairSetGlobalEnv = "set_global_env"
	RepairSetSkillEnv  = "set_skill_env"
	RepairAdoptHostEnv = "adopt_host_env"
	RepairCopyInstall  = "copy_install"
	RepairPipInstall   = "pip_install"
	RepairRecheck      = "recheck"
)

// RepairAction is one constrained step the repair assistant may suggest.
type RepairAction struct {
	Type    string `json:"type"`
	SkillID string `json:"skill_id,omitempty"`
	Name    string `json:"name,omitempty"`
	Value   string `json:"value,omitempty"` // set_* only; never logged when applied from host
	Pkg     string `json:"pkg,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

// RepairExecutor applies actions the person confirmed in the UI.
type RepairExecutor struct {
	Sources *EnvSources
	Global  *GlobalEnvStore
	PerSkill *EnvStore
	AdoptHost func(name string) error // copies host -> global without echoing
}

// Apply runs one action when allowed.
func (e *RepairExecutor) Apply(a RepairAction) error {
	if e == nil {
		return errors.New("skills: repair executor missing")
	}
	switch strings.TrimSpace(a.Type) {
	case RepairSetGlobalEnv:
		if strings.TrimSpace(a.Name) == "" {
			return errors.New("skills: empty env name")
		}
		if e.Global == nil {
			return errors.New("skills: global env store unavailable")
		}
		return e.Global.Set(a.Name, strings.TrimSpace(a.Value))
	case RepairSetSkillEnv:
		if strings.TrimSpace(a.SkillID) == "" || strings.TrimSpace(a.Name) == "" {
			return errors.New("skills: missing skill or env name")
		}
		if e.PerSkill == nil {
			return errors.New("skills: per-skill env store unavailable")
		}
		return e.PerSkill.Set(a.SkillID, a.Name, strings.TrimSpace(a.Value))
	case RepairAdoptHostEnv:
		if strings.TrimSpace(a.Name) == "" {
			return errors.New("skills: empty env name")
		}
		if e.AdoptHost != nil {
			return e.AdoptHost(a.Name)
		}
		if e.Global == nil {
			return errors.New("skills: global env store unavailable")
		}
		host := HostEnvFor()
		if host == nil || !host.IsSet(a.Name) {
			return fmt.Errorf("skills: %s not found in login environment", a.Name)
		}
		val := host.Get(a.Name)
		if val == "" {
			return fmt.Errorf("skills: %s not found in login environment", a.Name)
		}
		return e.Global.Set(a.Name, val)
	case RepairPipInstall:
		if err := ValidatePipPackage(a.Pkg); err != nil {
			return err
		}
		return RunPipInstall(context.Background(), a.Pkg)
	default:
		return fmt.Errorf("skills: unknown repair action %q", a.Type)
	}
}

// ParseRepairActions reads a JSON array from model output (fenced or raw).
func ParseRepairActions(text string) ([]RepairAction, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	if i := strings.Index(text, "```"); i >= 0 {
		rest := text[i+3:]
		if strings.HasPrefix(rest, "json") {
			rest = strings.TrimPrefix(rest, "json")
		}
		rest = strings.TrimSpace(rest)
		if j := strings.Index(rest, "```"); j >= 0 {
			text = strings.TrimSpace(rest[:j])
		}
	}
	var actions []RepairAction
	if err := json.Unmarshal([]byte(text), &actions); err != nil {
		// Maybe wrapped object
		var wrap struct {
			Actions []RepairAction `json:"actions"`
		}
		if err2 := json.Unmarshal([]byte(text), &wrap); err2 != nil {
			return nil, err
		}
		return wrap.Actions, nil
	}
	return actions, nil
}

// RedactReportForChat builds a JSON-safe view of a check report without secrets.
func RedactReportForChat(rep CheckReport) string {
	type item struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Status   string   `json:"status"`
		Summary  string   `json:"summary"`
		Blockers []string `json:"blockers"`
		Notes    string   `json:"notes,omitempty"`
	}
	var out struct {
		Summary string `json:"summary"`
		Items   []item `json:"items"`
	}
	out.Summary = rep.Summary
	for _, it := range rep.Items {
		var lines []string
		for _, b := range it.Blockers {
			lines = append(lines, blockerLineNoSecret(b))
		}
		out.Items = append(out.Items, item{
			ID: it.ID, Name: it.Name, Status: it.Status, Summary: it.Summary,
			Blockers: lines, Notes: it.Notes,
		})
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return string(b)
}

func blockerLineNoSecret(b CheckBlocker) string {
	line := b.Name
	if b.Detail != "" {
		line += ": " + b.Detail
	}
	if b.Kind == "env" {
		return line
	}
	return line
}

// RepairSystemPrompt tells the model how to help without leaking secrets.
func RepairSystemPrompt(locale string) string {
	lang := "English"
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "zh-hans", "zh-cn", "zh":
		lang = "Simplified Chinese"
	case "ja", "ja-jp":
		lang = "Japanese"
	}
	return fmt.Sprintf(`You help fix Agent Skill readiness blockers on a desktop. Reply in %s for prose.

Rules:
- Never print environment variable values or API keys; only name variables.
- Do not suggest arbitrary shell commands. Use only the action protocol below.
- Prefer adopt_host_env when a variable is likely in the user's login shell.
- For pip, use pip_install only after explaining; the app asks the user to confirm.
- For missing system tools (python, node), use copy_install with a short install hint.

When you propose steps, end with a JSON array in a fenced block tagged json:
[{"type":"message"} is wrong — valid types: message (in plain text only, not JSON), set_global_env (name,value), set_skill_env (skill_id,name,value), adopt_host_env (name), copy_install (hint), pip_install (pkg), recheck (skill_id optional).

Keep messages short. One json block per reply when proposing actions.`, lang)
}