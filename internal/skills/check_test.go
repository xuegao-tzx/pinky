package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

)

func TestCheckReportRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skill-check.json")
	st, err := OpenCheckStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rep := CheckReport{
		Items: []SkillCheckItem{{ID: "demo", Name: "Demo", Status: CheckPass, Summary: "ok"}},
	}
	if err := st.Save(rep); err != nil {
		t.Fatal(err)
	}
	got, err := OpenCheckStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Last().Items) != 1 || got.Last().Items[0].ID != "demo" {
		t.Fatalf("%+v", got.Last())
	}
}

func TestStaticInspectShortBody(t *testing.T) {
	sk := Skill{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(sk.Dir, "SKILL.md"), []byte("tiny\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := staticInspect(sk); len(got) == 0 {
		t.Fatalf("expected issues for short body")
	}
}

func TestParseCheckReply(t *testing.T) {
	v, s := parseCheckReply("verdict: issues\n- missing step 2")
	if v != CheckIssues || !strings.Contains(s, "missing") {
		t.Fatalf("%q %q", v, s)
	}
}

func TestCheckerNoEnabled(t *testing.T) {
	lib, _ := Open("")
	c := &Checker{Ready: func() error { return nil }}
	if _, err := c.Run(context.Background(), lib, nil); err != ErrNoEnabledSkills {
		t.Fatal(err)
	}
}