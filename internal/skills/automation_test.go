package skills

import (
	"strings"
	"testing"
)

func TestAutomationSkillIDs(t *testing.T) {
	l := &Library{skills: []Skill{
		{ID: "code-review-tool", Enabled: true},
		{ID: "cr-quality-checker", Enabled: true},
		{ID: "riding-tools", Enabled: true},
		{ID: "test-case-rag-plan", Enabled: true},
		{ID: "h5-ai-auto-test", Enabled: false},
		{ID: "other", Enabled: true},
	}}
	got := l.AutomationSkillIDs(true)
	want := []string{"code-review-tool", "cr-quality-checker"}
	if len(got) != len(want) {
		t.Fatalf("review ids: got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("review ids: got %v want %v", got, want)
		}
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
}

func contains(ss []string, x string) bool {
	for _, s := range ss {
		if s == x {
			return true
		}
	}
	return false
}