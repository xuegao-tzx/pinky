package gitlabhook

import (
	"strings"
	"testing"
)

func TestGitErrorRedactsToken(t *testing.T) {
	const tok = "glpat-SecretTokenValue"
	args := []string{"clone", "--depth", "50", "https://oauth2:" + tok + "@gitlab.example.com/group/app.git", "/tmp/work"}
	cmdLine := sanitizeGitArgs(args)
	out := sanitizeGitOutput("fatal: authentication failed for https://oauth2:"+tok+"@gitlab.example.com/", tok)
	combined := "git " + cmdLine + ": " + out
	if strings.Contains(combined, tok) {
		t.Fatalf("token leaked: %s", combined)
	}
	if strings.Contains(combined, "@gitlab") {
		t.Fatalf("credentialed URL in error: %s", combined)
	}
}

func TestRedactPublication(t *testing.T) {
	s := redactPublication("fail https://oauth2:tok@host/a.git", "tok", "sek")
	if strings.Contains(s, "tok") || strings.Contains(s, "sek") || strings.Contains(s, "@host") {
		t.Fatalf("%q", s)
	}
}