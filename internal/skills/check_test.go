package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckStoreUpsertItemConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skill-check.json")
	st, err := OpenCheckStore(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 2)
	save := func(id, status string) {
		_ = st.UpsertItem(SkillCheckItem{ID: id, Name: id, Status: status}, "en")
		done <- struct{}{}
	}
	go save("a", CheckReady)
	go save("b", CheckBlocked)
	<-done
	<-done
	got := st.Last()
	if len(got.Items) != 2 {
		t.Fatalf("%+v", got.Items)
	}
}

func TestCheckReportRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skill-check.json")
	st, err := OpenCheckStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rep := CheckReport{
		Items: []SkillCheckItem{{ID: "demo", Name: "Demo", Status: CheckReady, Summary: "ok"}},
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

func TestParseRequirementsFrontMatter(t *testing.T) {
	body := "---\nname: x\nrequires_bins: ffmpeg, node\nrequires_env: API_KEY\nrequires_pip: requests\nrequires_python: true\n---\nbody\n"
	req := ParseRequirements(body)
	if !req.NeedsPy || len(req.Bins) != 2 || len(req.Env) != 1 || len(req.Pip) != 1 {
		t.Fatalf("%+v", req)
	}
}

func TestProbeReadinessMissingEnv(t *testing.T) {
	dir := t.TempDir()
	sk := Skill{ID: "s", Dir: dir}
	_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# hi\n"), 0o644)
	store, _ := OpenEnvStore("")
	blockers, _ := ProbeReadiness("s", sk, "# hi", SkillRequirements{Env: []string{"NEEDED"}}, store.Resolve)
	if len(blockers) != 1 || blockers[0].Kind != "env" {
		t.Fatalf("%+v", blockers)
	}
	store.Set("s", "NEEDED", "val")
	blockers, _ = ProbeReadiness("s", sk, "# hi", SkillRequirements{Env: []string{"NEEDED"}}, store.Resolve)
	if len(blockers) != 0 {
		t.Fatalf("expected ready env: %v", blockers)
	}
}

func TestEnvStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skill-env.json")
	st, err := OpenEnvStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set("a", "KEY", "secret"); err != nil {
		t.Fatal(err)
	}
	st2, _ := OpenEnvStore(path)
	if st2.Get("a", "KEY") != "secret" {
		t.Fatal("reload")
	}
}

func TestCheckerNoEnabled(t *testing.T) {
	lib, _ := Open("")
	c := &Checker{}
	if _, err := c.Run(context.Background(), lib, nil); err != ErrNoEnabledSkills {
		t.Fatal(err)
	}
}

func TestCheckSkillWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: Demo\ndescription: d\n---\nbody\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(filepath.Join(dir, "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Import(skillDir); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, sk := range lib.List() {
		id = sk.ID
	}
	if id == "" {
		t.Fatal("no skill")
	}
	_ = lib.SetEnabled(id, false)
	c := &Checker{}
	item, err := c.CheckSkill(context.Background(), lib, id)
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != id {
		t.Fatalf("%+v", item)
	}
}

func TestMergeRequirementsJSON(t *testing.T) {
	req := MergeRequirementsJSON(SkillRequirements{}, `{"bins":["adb"],"env":["X"],"python":true}`)
	if len(req.Bins) != 1 || !req.NeedsPy || len(req.Env) != 1 {
		t.Fatalf("%+v", req)
	}
}

func TestNormalizeCheckStatus(t *testing.T) {
	if NormalizeCheckStatus("pass") != CheckReady || NormalizeCheckStatus("issues") != CheckBlocked {
		t.Fatal()
	}
}

func TestSummarizeBlockers(t *testing.T) {
	s := summarizeBlockers([]CheckBlocker{{Name: "API_KEY", Detail: "environment variable is not set"}})
	if !strings.Contains(s, "API_KEY") {
		t.Fatal(s)
	}
}