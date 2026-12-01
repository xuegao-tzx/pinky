package skills

import (
	"fmt"
	"sort"
	"strings"
)

// reviewSkillMatch reports whether an enabled skill is for code review.
func reviewSkillMatch(s Skill) bool {
	if !s.Enabled {
		return false
	}
	for _, field := range []string{strings.ToLower(s.ID), strings.ToLower(s.Name)} {
		if strings.Contains(field, "code-review") || strings.Contains(field, "code_review") {
			return true
		}
		if strings.HasPrefix(field, "cr-") || strings.Contains(field, "/cr-") {
			return true
		}
		for _, part := range strings.FieldsFunc(field, func(r rune) bool {
			return r == '/' || r == '-' || r == '_' || r == ' '
		}) {
			if part == "review" {
				return true
			}
		}
	}
	return false
}

// AutomationSkillIDs are enabled skills Automation CR tasks must read first.
// review picks code-review, cr-* and review-segment helpers; auto-test always
// names test-case-rag-plan first, then riding-tools and h5-ai-auto-test when on.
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
			if reviewSkillMatch(s) {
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

func pcAutoTestSkillMatch(s Skill) bool {
	if !s.Enabled {
		return false
	}
	id := strings.ToLower(strings.TrimSpace(s.ID))
	return id == "pc-auto-test" || strings.Contains(id, "pc-auto-test")
}

// AutomationSkillIDsDeskAutoTest lists skills for PC backend web tests.
func (l *Library) AutomationSkillIDsDeskAutoTest() []string {
	if l == nil {
		return nil
	}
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
	for _, s := range l.List() {
		if pcAutoTestSkillMatch(s) {
			add(s.ID)
			break
		}
	}
	for _, s := range l.List() {
		if s.Enabled && s.ID == "test-case-rag-plan" {
			add(s.ID)
			break
		}
	}
	return out
}

// AutomationBriefDeskAutoTest is the skill catalog for desk web auto tests.
func (l *Library) AutomationBriefDeskAutoTest() string {
	if l == nil {
		return ""
	}
	ids := l.AutomationSkillIDsDeskAutoTest()
	if len(ids) == 0 {
		return ""
	}
	return l.Brief(ids)
}

// AutomationPreambleDeskAutoTest introduces pc-auto-test for merge requests.
func AutomationPreambleDeskAutoTest(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("PC backend web automated test for this merge request.\n")
	b.WriteString("No phone is connected. Do not call phone_* tools.\n")
	b.WriteString("Call skill_read once for each required skill id below, then skill_run on the checked-out tree and/or use webview_* in Pinky to exercise backend pages as pc-auto-test describes.\n")
	b.WriteString("Required skill ids (in order):\n")
	for _, id := range ids {
		fmt.Fprintf(&b, "- %s\n", id)
	}
	b.WriteString("Start with pc-auto-test for SSO login, case execution, and the test report.\n")
	b.WriteString("Use test-case-rag-plan when the skill asks, with the merge request source on disk.\n")
	return strings.TrimRight(b.String(), "\n")
}

// AutomationBrief is the skill catalog for an Automation CR task, limited
// to AutomationSkillIDs when any apply.
func (l *Library) AutomationBrief(review bool) string {
	if l == nil {
		return ""
	}
	ids := l.AutomationSkillIDs(review)
	if len(ids) == 0 {
		if review {
			return ""
		}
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
		b.WriteString("The merge request source is checked out on disk. Do not use any phone_* tools.\n")
		b.WriteString("Call skill_read once for each required skill id below, then skill_run on that checked-out tree as each skill describes, before you finish.\n")
		b.WriteString("Do not skip skill_read even if you think you already know the skill.\n")
	} else {
		b.WriteString("Automated test workflow for this merge request.\n")
		b.WriteString("Before phone_launch, phone_tap, or any other phone_* tool, call skill_read once for each required skill id below and follow what you read with skill_run when the skill tells you to.\n")
		b.WriteString("Do not skip skill_read even if you think you already know the skill.\n")
	}
	b.WriteString("Required skill ids (in order):\n")
	for _, id := range ids {
		fmt.Fprintf(&b, "- %s\n", id)
	}
	if !review {
		b.WriteString("Start with test-case-rag-plan to turn the merge request into test cases, then run those cases on the phone.\n")
		b.WriteString("For phone_launch, use only the Android package name or iOS bundle id from the task—not a display name.\n")
		b.WriteString("When preparing riding test data (造数), use only the in-app simulator or virtual bike flows from riding-tools and h5-ai-auto-test. Never use a real bike (真车) in production or on a FAT phone.\n")
		b.WriteString("If a bike is unavailable (no response after 确认开锁, bike not available, 造数 failure, or similar), switch to a different simulator bike and retry. Up to 3 retries after the first attempt (4 attempts total); each retry must use a different bike. After all attempts fail, record the last reason and finish on the failure path.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}