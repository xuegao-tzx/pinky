package gitlabhook

import (
	"strings"
	"testing"
)

func TestPathCommentPlainTextNotHTML(t *testing.T) {
	note := pathComment("代码 CR", "verdict: pass\nsummary", "http://127.0.0.1:7465/reports/mr-1-cr/?t=abc")
	if !strings.Contains(note, "verdict: pass") || !strings.Contains(note, "报告:") || strings.Contains(strings.ToLower(note), "<!doctype") {
		t.Fatalf("%q", note)
	}
}