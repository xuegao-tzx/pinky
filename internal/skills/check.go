package skills

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Skill check outcomes (legacy aliases kept for older JSON).
const (
	CheckPass   = "pass"
	CheckIssues = "issues"
	CheckFailed = "failed"
)

// ErrNoEnabledSkills means every skill is turned off.
var ErrNoEnabledSkills = fmt.Errorf("skills: no enabled skills")

// ErrCheckBusy means a skill readiness check is already running.
var ErrCheckBusy = errors.New("skills: check already running")

// CompleteText calls the configured model once (for tests, inject a stub).
type CompleteText func(ctx context.Context, system, user string) (string, error)

// SkillCheckItem is one enabled skill's readiness result.
type SkillCheckItem struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Status   string         `json:"status"`
	Summary  string         `json:"summary"`
	Blockers []CheckBlocker `json:"blockers,omitempty"`
	Notes    string         `json:"notes,omitempty"`
}

// CheckReport is a full readiness run.
type CheckReport struct {
	At      time.Time        `json:"at"`
	Items   []SkillCheckItem `json:"items"`
	Summary string           `json:"summary"`
	Model   string           `json:"model,omitempty"` // skipped, used, failed
}

// Checker runs runtime readiness checks for enabled skills.
type Checker struct {
	Locale   string
	Env      *EnvStore
	Sources  *EnvSources
	Complete CompleteText // optional: extract requirements from SKILL.md
	UseModel bool         // set from outside when Ask Pinky model is configured
	Autofix  bool         // install declared pip deps into Pinky's venv
}

// Run checks every enabled skill. onItem is called after each skill when non-nil.
func (c *Checker) Run(ctx context.Context, lib *Library, onItem func(SkillCheckItem)) (CheckReport, error) {
	if lib == nil {
		return CheckReport{}, fmt.Errorf("skills: no library")
	}
	enabled := enabledSkills(lib)
	if len(enabled) == 0 {
		return CheckReport{}, ErrNoEnabledSkills
	}
	rep := CheckReport{At: time.Now().UTC()}
	if !c.UseModel || c.Complete == nil {
		rep.Model = "skipped"
	} else {
		rep.Model = "used"
	}
	for _, sk := range enabled {
		item := c.checkOne(ctx, lib, sk)
		rep.Items = append(rep.Items, item)
		if onItem != nil {
			onItem(item)
		}
	}
	rep.Summary = SummarizeCheck(rep.Items, c.Locale)
	return rep, nil
}

// CheckOne re-checks a single enabled skill by id.
func (c *Checker) CheckOne(ctx context.Context, lib *Library, id string) (SkillCheckItem, error) {
	if lib == nil {
		return SkillCheckItem{}, fmt.Errorf("skills: no library")
	}
	sk, err := lib.get(id)
	if err != nil {
		return SkillCheckItem{}, err
	}
	if !sk.Enabled {
		return SkillCheckItem{}, fmt.Errorf("skills: skill %q is not enabled", id)
	}
	return c.checkOne(ctx, lib, sk), nil
}

// CheckSkill runs readiness for one skill whether it is enabled or not.
func (c *Checker) CheckSkill(ctx context.Context, lib *Library, id string) (SkillCheckItem, error) {
	if lib == nil {
		return SkillCheckItem{}, fmt.Errorf("skills: no library")
	}
	sk, err := lib.get(id)
	if err != nil {
		return SkillCheckItem{}, err
	}
	return c.checkOne(ctx, lib, sk), nil
}

func enabledSkills(lib *Library) []Skill {
	var out []Skill
	for _, s := range lib.List() {
		if s.Enabled {
			out = append(out, s)
		}
	}
	return out
}

func (c *Checker) checkOne(ctx context.Context, lib *Library, sk Skill) SkillCheckItem {
	item := SkillCheckItem{ID: sk.ID, Name: sk.Name, Status: CheckReady}
	body, _, err := lib.Read(sk.ID)
	if err != nil {
		item.Status = CheckFailed
		item.Summary = err.Error()
		return item
	}
	req := ParseRequirements(body)
	if c.UseModel && c.Complete != nil {
		text, merr := c.Complete(ctx, extractSystemPrompt(c.Locale), extractUserPrompt(sk, body))
		if merr != nil {
			item.Notes = joinSummaries(item.Notes, "model-assisted requirement extraction failed")
		} else {
			req = MergeRequirementsJSON(req, text)
		}
	} else if item.Notes == "" && (len(req.Bins)+len(req.Env)+len(req.Pip) == 0) && !req.NeedsPy {
		item.Notes = "structured requires_* front matter not found; only conservative checks ran"
	}
	var lookup EnvLookup
	switch {
	case c.Sources != nil:
		lookup = c.Sources.Lookup
	case c.Env != nil:
		lookup = c.Env.Resolve
	default:
		lookup = func(_, name string) string {
			return strings.TrimSpace(os.Getenv(name))
		}
	}
	lookup = SkillEnvLookup(lib, lookup)
	probeReq := ProbeRequirements(body, req)
	blockers, notes := ProbeReadiness(sk.ID, sk, body, probeReq, lookup)
	allNotes := append([]string(nil), notes...)
	if c.Autofix {
		allNotes = append(allNotes, AutofixReadiness(ctx, sk.ID, sk, body)...)
		blockers, notes = ProbeReadiness(sk.ID, sk, body, probeReq, lookup)
		allNotes = append(allNotes, notes...)
	}
	if len(allNotes) > 0 {
		item.Notes = joinSummaries(item.Notes, strings.Join(allNotes, "; "))
	}
	item.Blockers = blockers
	if len(blockers) > 0 {
		item.Status = CheckBlocked
		item.Summary = summarizeBlockers(blockers)
	} else if sk.Dir != "" {
		if _, err := os.Stat(filepath.Join(sk.Dir, "SKILL.md")); err != nil {
			item.Status = CheckFailed
			item.Summary = "SKILL.md missing"
		} else {
			item.Summary = readySummary(c.Locale)
		}
	}
	return item
}

func summarizeBlockers(blockers []CheckBlocker) string {
	return strings.Join(SafeBlockerLines(blockers), "; ")
}

// SafeBlockerLines formats blockers for UI or reports without secret values.
func SafeBlockerLines(blockers []CheckBlocker) []string {
	var parts []string
	for _, b := range blockers {
		if b.Name != "" {
			parts = append(parts, b.Name+": "+b.Detail)
		} else {
			parts = append(parts, b.Detail)
		}
	}
	return parts
}

func readySummary(locale string) string {
	switch strings.ToLower(locale) {
	case "zh-hans", "zh-cn", "zh":
		return "可在此设备运行"
	case "ja", "ja-jp":
		return "この環境で実行可能"
	default:
		return "Ready on this machine"
	}
}

func extractSystemPrompt(locale string) string {
	lang := "English"
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "zh-hans", "zh-cn", "zh":
		lang = "Simplified Chinese"
	case "ja", "ja-jp":
		lang = "Japanese"
	}
	return fmt.Sprintf(`You extract RUNTIME requirements to run an Agent Skill on a desktop machine. Do not comment on writing quality.
Reply with JSON only (no markdown), keys: bins (string array), env (string array), pip (string array), python (boolean), files (string array, paths relative to the skill folder).
Include only clearly stated needs: commands, env vars, pip packages, required files. Do not invent secrets.
Use %s in any string values if needed.`, lang)
}

func extractUserPrompt(sk Skill, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Skill id: %s\nName: %s\n\n--- SKILL.md ---\n%s\n--- end ---\n", sk.ID, sk.Name, body)
	return b.String()
}

// SummarizeCheck builds the report header line for a list of items.
func SummarizeCheck(items []SkillCheckItem, locale string) string {
	if len(items) == 0 {
		return ""
	}
	ready, blocked, failed := 0, 0, 0
	for _, it := range items {
		st := NormalizeCheckStatus(it.Status)
		switch st {
		case CheckReady:
			ready++
		case CheckFailed:
			failed++
		default:
			blocked++
		}
	}
	switch strings.ToLower(locale) {
	case "zh-hans", "zh-cn", "zh":
		return fmt.Sprintf("已检查 %d 个 Skill：%d 就绪，%d 受阻，%d 检查失败。", len(items), ready, blocked, failed)
	case "ja", "ja-jp":
		return fmt.Sprintf("%d 件のスキルを確認：実行可能 %d、要対応 %d、失敗 %d。", len(items), ready, blocked, failed)
	default:
		return fmt.Sprintf("Checked %d skills: %d ready, %d blocked, %d failed.", len(items), ready, blocked, failed)
	}
}

func joinSummaries(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "; " + b
}