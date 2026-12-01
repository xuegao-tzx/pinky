package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHeuristicRequirements(t *testing.T) {
	body := "Run `pip install pandas` and use $API_TOKEN. $FOO is a shell local.\n"
	req := heuristicRequirements(body, SkillRequirements{})
	if !req.NeedsPy || len(req.Pip) == 0 || len(req.Env) != 1 || req.Env[0] != "API_TOKEN" {
		t.Fatalf("%+v", req)
	}
}

func TestProbeReadinessMissingBin(t *testing.T) {
	dir := t.TempDir()
	sk := Skill{Dir: dir}
	_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("x"), 0o644)
	blockers, _ := ProbeReadiness("id", sk, "x", SkillRequirements{Bins: []string{"definitely-not-a-real-binary-xyz"}}, nil)
	if len(blockers) != 1 || blockers[0].Kind != "bin" {
		t.Fatalf("%+v", blockers)
	}
}