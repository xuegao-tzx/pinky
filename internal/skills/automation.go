package skills

import (
	"fmt"
	"sort"
	"strings"
)

// AutomationSkillIDs are enabled skills Automation CR tasks must read first.
// review picks code-review and cr-* helpers; auto-test always names
// test-case-rag-plan first, then riding-tools and h5-ai-auto-test when on.
func (l *Library) AutomationSkillIDs(review bool) []string {
	if l == nil {
		return nil
	}
	all := l.List()
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	if review {
		for _, s := range all {
			if !s.Enabled {
				continue
			}
			id := strings.ToLower(s.ID)
			if strings.HasPrefix(id, "code-review") || strings.HasPrefix(id, "cr-") {
				add(s.ID)
			}
		}
		sort.Strings(out)
		return out
	}
	for _, s := range all {
		if s.ID == "test-case-rag-plan" {
			add(s.ID)
			break
		}
	}
	for _, id := range []string{"riding-tools", "h5-ai-auto-test"} {
		for _, s := range all {
			if s.Enabled && s.ID == id {
				add(id)
				break
			}
		}
	}
	return out
}

// AutomationBrief is the skill catalog for an Automation CR task, limited
// to AutomationSkillIDs when any apply.
func (l *Library) AutomationBrief(review bool) string {
	if l == nil {
		return ""
	}
	ids := l.AutomationSkillIDs(review)
	if len(ids) == 0 {
		return l.Prompt()
	}
	return l.Brief(ids)
}

// AutomationPreamble tells the model to skill_read and skill_run before
// phone work. ids are the configured AutomationSkillIDs.
func AutomationPreamble(review bool, ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	var b strings.Builder
	if review {
		b.WriteString("Code review workflow for this merge request.\n")
	} else {
		b.WriteString("Automated test workflow for this merge request.\n")
	}
	b.WriteString("Before phone_launch, phone_tap, or any other phone_* tool, call skill_read once for each required skill id below and follow what you read with skill_run when the skill tells you to.\n")
	b.WriteString("Do not skip skill_read even if you think you already know the skill.\n")
	b.WriteString("Required skill ids (in order):\n")
	for _, id := range ids {
		fmt.Fprintf(&b, "- %s\n", id)
	}
	if !review {
		b.WriteString("Start with test-case-rag-plan to turn the merge request into test cases, then run those cases on the phone.\n")
		b.WriteString("For phone_launch, use only the Android package name or iOS bundle id from the task—not a display name.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}