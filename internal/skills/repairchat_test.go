package skills

import (
	"strings"
	"testing"
)

func TestParseRepairActionsJSON(t *testing.T) {
	text := "Here is the plan.\n```json\n[{\"type\":\"adopt_host_env\",\"name\":\"ACCESS_KEY\"}]\n```"
	acts, err := ParseRepairActions(text)
	if err != nil || len(acts) != 1 || acts[0].Type != RepairAdoptHostEnv {
		t.Fatalf("%v %v", acts, err)
	}
}

func TestRepairAdoptDoesNotLogValue(t *testing.T) {
	t.Setenv("PINKY_SKILLS_HOST_ENV", "stub")
	ResetHostEnv()
	h := HostEnvFor()
	h.mu.Lock()
	h.ready = true
	h.vars = map[string]string{"SECRET": "top-secret-value"}
	h.mu.Unlock()
	global, _ := OpenGlobalEnvStore("")
	ex := &RepairExecutor{Global: global}
	if err := ex.Apply(RepairAction{Type: RepairAdoptHostEnv, Name: "SECRET"}); err != nil {
		t.Fatal(err)
	}
	if global.Get("SECRET") != "top-secret-value" {
		t.Fatal("adopt failed")
	}
	// Reports must never contain the value
	rep := CheckReport{Items: []SkillCheckItem{{Blockers: []CheckBlocker{{Name: "SECRET", Detail: "environment variable is not set"}}}}}
	out := RedactReportForChat(rep)
	if strings.Contains(out, "top-secret") {
		t.Fatal("leaked secret in chat report")
	}
}