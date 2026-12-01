package skills

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestHostEnvLoadDiagStub(t *testing.T) {
	var buf bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { SetLogger(nil) })

	ResetHostEnv()
	t.Setenv("PINKY_SKILLS_HOST_ENV", "stub")
	_ = HostEnvFor().PathDirs()

	if !strings.Contains(buf.String(), "host env loaded") {
		t.Fatalf("expected host env log, got %q", buf.String())
	}
	if strings.Contains(buf.String(), "ACCESS_KEY=yes") {
		t.Fatal("log must not claim secrets are set without prefix")
	}
}

func TestLogSkillCheckEndBlockers(t *testing.T) {
	var buf bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { SetLogger(nil) })

	rep := CheckReport{
		Model:   "used",
		Summary: "1 blocked",
		Items: []SkillCheckItem{{
			ID:     "demo",
			Status: CheckBlocked,
			Blockers: []CheckBlocker{
				{Kind: "env", Name: "API_KEY", Detail: "environment variable is not set"},
			},
		}},
	}
	LogSkillCheckEnd("all", rep, nil)
	out := buf.String()
	if !strings.Contains(out, "skill check blocker") {
		t.Fatalf("missing blocker log: %q", out)
	}
	if strings.Contains(out, "API_KEY=") {
		t.Fatal("must not log env values")
	}
	if !strings.Contains(out, "kind=env") && !strings.Contains(out, `"kind":"env"`) {
		// text handler uses key=value
		if !strings.Contains(out, "kind") {
			t.Fatalf("missing kind: %q", out)
		}
	}
}