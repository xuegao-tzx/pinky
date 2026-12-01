package skills

import "testing"

func TestProbeRequirementsDropsModelEnv(t *testing.T) {
	body := "---\nrequires_env: DECLARED_ENV\n---\nUse $FOO from the shell.\n"
	req := ParseRequirements(body)
	req.Env = uniq(append(req.Env, "MODEL_ONLY", "ENV"))
	req.Inferred = true
	got := ProbeRequirements(body, req)
	for _, name := range []string{"MODEL_ONLY", "ENV"} {
		for _, e := range got.Env {
			if e == name {
				t.Fatalf("model-only env %q should not be probed: %+v", name, got.Env)
			}
		}
	}
	found := false
	for _, e := range got.Env {
		if e == "DECLARED_ENV" {
			found = true
		}
	}
	if !found {
		t.Fatalf("declared env missing: %+v", got.Env)
	}
	if len(got.Pip) != len(req.Pip) {
		t.Fatalf("pip should be kept from merged req")
	}
}

func TestHeuristicEnvIgnoresShellLocals(t *testing.T) {
	body := "RK=\"python3 $SKILL_DIR/scripts/rule-kit.py\"\nfor f in \"$SKILL_HOOKS_DIR\"/*.kiro.hook; do target=\"$TARGET_DIR/$f\"; done\n[ -d \"$ROOT\" ] && FOUND=$(find \"$ROOT\" -name \"$SERVICE\")\nNeeds $DITING_TOKEN and $HBCLI_ENV.\n"
	got := heuristicRequirements(body, SkillRequirements{})
	want := map[string]bool{"DITING_TOKEN": true, "HBCLI_ENV": true}
	if len(got.Env) != len(want) {
		t.Fatalf("env = %v", got.Env)
	}
	for _, name := range got.Env {
		if !want[name] {
			t.Fatalf("unexpected env %q in %v", name, got.Env)
		}
	}
}

func TestValidRequiredFilesSkipsGlobs(t *testing.T) {
	got := validRequiredFiles([]string{"scripts/rule-kit.py", "references/L3-{businessLineId}.md", "scenes/admin-config/registry/*.json"})
	if len(got) != 1 || got[0] != "scripts/rule-kit.py" {
		t.Fatalf("got %v", got)
	}
}
