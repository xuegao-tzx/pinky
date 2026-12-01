package skills

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Skill check outcomes.
const (
	CheckPass   = "pass"
	CheckIssues = "issues"
	CheckFailed = "failed"
)

// ErrNoEnabledSkills means every skill is turned off.
var ErrNoEnabledSkills = fmt.Errorf("skills: no enabled skills")

// ErrModelNotConfigured means Ask Pinky is off or has no model.
var ErrModelNotConfigured = fmt.Errorf("skills: model not configured")

// SkillCheckItem is one enabled skill's self-check result.
type SkillCheckItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

// CheckReport is a full self-check run.
type CheckReport struct {
	At      time.Time        `json:"at"`
	Items   []SkillCheckItem `json:"items"`
	Summary string           `json:"summary"`
}

// CompleteText calls the configured model once (for tests, inject a stub).
type CompleteText func(ctx context.Context, system, user string) (string, error)

// Checker runs inspect-only skill self-checks with the in-app model.
type Checker struct {
	Locale string
	Ready  func() error
	Complete CompleteText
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
	if c.Ready != nil {
		if err := c.Ready(); err != nil {
			return CheckReport{}, err
		}
	}
	rep := CheckReport{At: time.Now().UTC()}
	for _, sk := range enabled {
		item := c.checkOne(ctx, lib, sk)
		rep.Items = append(rep.Items, item)
		if onItem != nil {
			onItem(item)
		}
	}
	rep.Summary = summarizeCheck(rep.Items, c.Locale)
	return rep, nil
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
	item := SkillCheckItem{ID: sk.ID, Name: sk.Name, Status: CheckPass}
	if issues := staticInspect(sk); len(issues) > 0 {
		item.Status = CheckIssues
		item.Summary = strings.Join(issues, "; ")
	}
	if c.Complete == nil {
		if item.Summary == "" {
			item.Status = CheckFailed
			item.Summary = "model not available"
		}
		return item
	}
	body, files, err := lib.Read(sk.ID)
	if err != nil {
		item.Status = CheckFailed
		item.Summary = err.Error()
		return item
	}
	refs := missingReferences(sk.Dir, body)
	if len(refs) > 0 {
		if item.Status == CheckPass {
			item.Status = CheckIssues
		}
		item.Summary = joinSummaries(item.Summary, "missing files: "+strings.Join(refs, ", "))
	}
	text, err := c.Complete(ctx, checkSystemPrompt(c.Locale), checkUserPrompt(sk, body, files, refs))
	if err != nil {
		item.Status = CheckFailed
		item.Summary = joinSummaries(item.Summary, err.Error())
		return item
	}
	v, sum := parseCheckReply(text)
	switch v {
	case CheckPass:
		if item.Status == CheckIssues {
			item.Summary = joinSummaries(item.Summary, sum)
		} else {
			item.Status = CheckPass
			if sum != "" {
				item.Summary = sum
			} else {
				item.Summary = item.Summary // keep static only if any
			}
		}
	case CheckIssues:
		item.Status = CheckIssues
		item.Summary = joinSummaries(item.Summary, sum)
	default:
		if item.Status == CheckPass {
			item.Status = CheckIssues
		}
		if sum != "" {
			item.Summary = joinSummaries(item.Summary, sum)
		} else if item.Summary == "" {
			item.Summary = strings.TrimSpace(text)
		}
	}
	return item
}

func staticInspect(sk Skill) []string {
	var issues []string
	if sk.Dir == "" {
		return []string{"skill has no folder on disk"}
	}
	path := filepath.Join(sk.Dir, "SKILL.md")
	data, err := os.ReadFile(path)
	if err != nil {
		return []string{"SKILL.md missing or unreadable"}
	}
	if len(strings.TrimSpace(string(data))) < 20 {
		issues = append(issues, "SKILL.md is empty or too short")
	}
	if !strings.Contains(string(data), "name:") || !strings.Contains(string(data), "description:") {
		issues = append(issues, "SKILL.md front matter may be incomplete")
	}
	return issues
}

var refPathRE = regexp.MustCompile(`(?m)(?:^|\s)([\w./-]+\.(?:md|yaml|yml|json|sh|py|js|ts|txt))\b`)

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

var checkVerdictRE = regexp.MustCompile(`(?i)^verdict\s*[:：]\s*(pass|issues|fail|failed)\s*$`)

func parseCheckReply(text string) (verdict, summary string) {
	text = strings.TrimSpace(text)
	lines := strings.Split(text, "\n")
	var rest []string
	for _, ln := range lines {
		if m := checkVerdictRE.FindStringSubmatch(strings.TrimSpace(ln)); len(m) >= 2 {
			verdict = strings.ToLower(m[1])
			if verdict == "fail" {
				verdict = CheckIssues
			}
			continue
		}
		rest = append(rest, ln)
	}
	summary = strings.TrimSpace(strings.Join(rest, "\n"))
	if verdict == "" && summary != "" {
		low := strings.ToLower(summary)
		if strings.Contains(low, "no issues") || strings.Contains(low, "looks good") {
			verdict = CheckPass
		} else {
			verdict = CheckIssues
		}
	}
	if verdict == "" {
		verdict = CheckPass
	}
	return verdict, summary
}

func checkSystemPrompt(locale string) string {
	lang := "English"
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "zh-hans", "zh-cn", "zh":
		lang = "Simplified Chinese"
	case "ja", "ja-jp":
		lang = "Japanese"
	}
	return fmt.Sprintf(`You audit one imported Agent Skill for OhoPinky. You only inspect text and file lists; do not run commands, phones, or GitLab.
Reply in %s with:
verdict: pass
or
verdict: issues
Then a short summary (2-6 lines) and bullet lines for concrete problems (missing files, contradictions, empty sections, broken steps).
Do not invent secrets. Do not suggest editing files unless something is clearly broken.`, lang)
}

func checkUserPrompt(sk Skill, body string, files []string, missing []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Skill id: %s\nName: %s\nDescription: %s\nDirectory: %s\n\n", sk.ID, sk.Name, sk.Description, sk.Dir)
	b.WriteString("Files beside SKILL.md:\n")
	for _, f := range files {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	if len(missing) > 0 {
		b.WriteString("\nReferenced paths not found on disk:\n")
		for _, m := range missing {
			fmt.Fprintf(&b, "- %s\n", m)
		}
	}
	b.WriteString("\n--- SKILL.md (as skill_read returns) ---\n")
	b.WriteString(body)
	b.WriteString("\n--- end ---\n")
	return b.String()
}

func summarizeCheck(items []SkillCheckItem, locale string) string {
	if len(items) == 0 {
		return ""
	}
	pass, issues, failed := 0, 0, 0
	for _, it := range items {
		switch it.Status {
		case CheckPass:
			pass++
		case CheckFailed:
			failed++
		default:
			issues++
		}
	}
	switch strings.ToLower(locale) {
	case "zh-hans", "zh-cn", "zh":
		return fmt.Sprintf("已检查 %d 个 Skill：%d 通过，%d 有问题，%d 检查失败。", len(items), pass, issues, failed)
	case "ja", "ja-jp":
		return fmt.Sprintf("%d 件のスキルを確認：合格 %d、問題 %d、失敗 %d。", len(items), pass, issues, failed)
	default:
		return fmt.Sprintf("Checked %d skills: %d passed, %d with issues, %d failed.", len(items), pass, issues, failed)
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