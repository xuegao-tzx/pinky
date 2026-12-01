package skills

import (
	"strings"
	"testing"
)

func TestAutomationSkillIDs(t *testing.T) {
	l := &Library{skills: []Skill{
		{ID: "code-review-tool", Enabled: true},
		{ID: "cr-quality-checker", Enabled: true},
		{ID: "android-review-sentinel", Name: "Android Review", Enabled: true},
		{ID: "riding-tools", Enabled: true},
		{ID: "test-case-rag-plan", Enabled: true},
		{ID: "h5-ai-auto-test", Enabled: false},
		{ID: "other", Enabled: true},
	}}
	got := l.AutomationSkillIDs(true)
	if !contains(got, "code-review-tool") || !contains(got, "cr-quality-checker") || !contains(got, "android-review-sentinel") {
		t.Fatalf("review ids: got %v", got)
	}
	empty := (&Library{skills: []Skill{{ID: "riding-tools", Enabled: true}}}).AutomationSkillIDs(true)
	if len(empty) != 0 {
		t.Fatalf("non-cr skill matched: %v", empty)
	}
	pDesk := AutomationPreamble(true, []string{"code-review-tool"})
	if strings.Contains(pDesk, "phone_launch") {
		t.Fatalf("desk preamble mentions phone: %s", pDesk)
	}
	got = l.AutomationSkillIDs(false)
	if len(got) < 1 || got[0] != "test-case-rag-plan" {
		t.Fatalf("auto-test ids: %v", got)
	}
	if !contains(got, "riding-tools") {
		t.Fatalf("auto-test missing riding-tools: %v", got)
	}
	if contains(got, "h5-ai-auto-test") {
		t.Fatal("disabled skill was required")
	}
	p := AutomationPreamble(false, []string{"test-case-rag-plan", "riding-tools"})
	if !strings.Contains(p, "skill_read") || !strings.Contains(p, "test-case-rag-plan") {
		t.Fatalf("preamble:\n%s", p)
	}
	if !strings.Contains(p, "simulator") || !strings.Contains(p, "真车") || !strings.Contains(p, "4 attempts") {
		t.Fatalf("riding constraints missing:\n%s", p)
	}
}

func contains(ss []string, x string) bool {
	for _, s := range ss {
		if s == x {
			return true
		}
	}
	return false
}