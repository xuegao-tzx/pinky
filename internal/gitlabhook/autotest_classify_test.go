package gitlabhook

import (
	"strings"
	"testing"
)

func TestClassifyHeuristicBackend(t *testing.T) {
	snap := Snapshot{Title: "运营后台列表筛选优化", Description: "管理端 vue 页面"}
	target, _ := classifyHeuristic("", snap)
	if target != AutoTestTargetBackendWeb {
		t.Fatalf("got %q", target)
	}
}

func TestClassifyHeuristicApp(t *testing.T) {
	snap := Snapshot{Title: "骑行 App 解锁流程", Description: "android riding unlock"}
	target, _ := classifyHeuristic("", snap)
	if target != AutoTestTargetApp {
		t.Fatalf("got %q", target)
	}
}

func TestPromptForDeskAutoTest(t *testing.T) {
	s := promptForDeskAutoTest(Project{Project: "group/app"}, Event{IID: 3}, Snapshot{Title: "后台"}, []string{"pc-auto-test"}, "/tmp/mr", "model")
	for _, p := range []string{"pc-auto-test", "phone_*", "/tmp/mr", "verdict:"} {
		if !strings.Contains(s, p) {
			t.Fatalf("prompt missing %q: %q", p, s)
		}
	}
}