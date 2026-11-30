package gitlabhook

import (
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/mcp"
)

func TestSummarizeStoppedTask(t *testing.T) {
	done := mcp.Task{
		End: "stopped", Summary: "stopped",
		UsageKnown: true, InputTokens: 100, OutputTokens: 50, Tokens: 150,
		Log: []mcp.TaskStep{{Tool: "skill_read", Intent: "test-case-rag-plan", Output: "ok", Status: "settled", At: time.Now()}},
	}
	sum := summarizeTaskResult(done)
	if !strings.Contains(sum, "已停止") || !strings.Contains(sum, "skill_read") || !strings.Contains(sum, "Token") {
		t.Fatalf("sum:\n%s", sum)
	}
}

func TestFormatAutoTestSummary(t *testing.T) {
	got := formatAutoTestSummary("pixel", "verdict: fail")
	if !strings.Contains(got, "pixel:\nverdict") {
		t.Fatalf("%q", got)
	}
}