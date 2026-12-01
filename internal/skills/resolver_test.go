package skills

import (
	"os"
	"testing"
)

func TestEnvSourcesResolveOrder(t *testing.T) {
	t.Setenv("PINKY_SKILLS_HOST_ENV", "stub")
	ResetHostEnv()
	host := HostEnvFor()
	host.mu.Lock()
	host.ready = true
	host.vars = map[string]string{"HOST_ONLY": "from-host"}
	host.mu.Unlock()

	per, _ := OpenEnvStore("")
	global, _ := OpenGlobalEnvStore("")
	_ = per.Set("sk", "VAR", "per-skill")
	_ = global.Set("VAR", "global")
	_ = global.Set("GLOBAL_ONLY", "g")

	src := NewEnvSources(per, global)

	t.Setenv("VAR", "process")
	if v := src.Resolve("sk", "VAR"); v != "process" {
		t.Fatalf("process: got %q", v)
	}
	t.Setenv("VAR", "")
	if v := src.Resolve("sk", "VAR"); v != "per-skill" {
		t.Fatalf("per-skill: got %q", v)
	}
	_ = per.Set("sk", "VAR", "")
	if v := src.Resolve("sk", "VAR"); v != "global" {
		t.Fatalf("global: got %q", v)
	}
	if v := src.Resolve("sk", "HOST_ONLY"); v != "from-host" {
		t.Fatalf("host: got %q", v)
	}
	if v := src.Resolve("sk", "GLOBAL_ONLY"); v != "g" {
		t.Fatalf("global only: got %q", v)
	}
}

func TestRedactReportForChatNoSecrets(t *testing.T) {
	rep := CheckReport{
		Items: []SkillCheckItem{{
			ID: "s", Name: "S", Status: CheckBlocked,
			Blockers: []CheckBlocker{{Kind: "env", Name: "ACCESS_KEY", Detail: "environment variable is not set"}},
		}},
	}
	text := RedactReportForChat(rep)
	if os.Getenv("ACCESS_KEY") != "" {
		// still must not echo stored values
	}
	if containsSecret(text, "sk-") {
		t.Fatal("report leaked secret pattern")
	}
	if !containsSecret(text, "ACCESS_KEY") {
		t.Fatal("should name var without value")
	}
}

func containsSecret(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s == sub || len(s) > 0 && stringContains(s, sub))
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}