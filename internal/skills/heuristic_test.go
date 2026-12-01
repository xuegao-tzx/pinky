package skills

import "testing"

func TestGitLabProseDoesNotRequireGit(t *testing.T) {
	body := "# Code review\nUse GitLab and GitHub webhooks. No local clone.\n"
	req := ParseRequirements(body)
	for _, b := range req.Bins {
		if b == "git" {
			t.Fatalf("unexpected git bin: %+v", req)
		}
	}
}

func TestCasualPythonMentionDoesNotNeedPython(t *testing.T) {
	body := "This skill mentions python in documentation but runs no scripts.\n"
	req := ParseRequirements(body)
	if req.NeedsPy {
		t.Fatalf("%+v", req)
	}
}

func TestPythonCommandNeedsPython(t *testing.T) {
	body := "Run `python3 tools/run.py` to start.\n"
	req := ParseRequirements(body)
	if !req.NeedsPy {
		t.Fatal("expected python")
	}
}