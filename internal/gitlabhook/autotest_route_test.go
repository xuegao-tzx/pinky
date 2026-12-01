package gitlabhook

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/skills"
)

func TestAutoTestPcSkillProblem(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "pc-auto-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# pc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := skills.Open(filepath.Join(root, "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Import(dir); err != nil {
		t.Fatal(err)
	}
	if msg := autoTestPcSkillProblem(lib); msg != "" {
		t.Fatal(msg)
	}
	_ = lib.SetEnabled("pc-auto-test", false)
	if msg := autoTestPcSkillProblem(lib); msg == "" {
		t.Fatal("expected disabled message")
	}
}

func TestRunAutoTestRoutesBackendWithoutPhones(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "pc-auto-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# pc\n"), 0o644)
	lib, _ := skills.Open(filepath.Join(root, "skills.json"))
	_ = lib.Import(dir)
	done := make(chan struct{}, 1)
	tasks := &gateTasks{release: done, done: make(chan struct{}, 1)}
	r := &Runner{
		Tasks: tasks, Skills: lib,
		Checkout: func(ctx context.Context, _ *Client, _ Event, dir string) error {
			return os.WriteFile(filepath.Join(dir, "admin.vue"), []byte("//\n"), 0o644)
		},
		WorkRoot: func() string { return root },
	}
	proj := Project{Project: "g/app", AutoTest: true, Token: "t"}
	ev := Event{IID: 1, SHA: "abc"}
	snap := Snapshot{Title: "运营后台页面优化", Description: "管理端"}
	gate := &checkoutGate{run: r, ctx: context.Background(), cli: &Client{}, ev: ev}
	res := r.runAutoTestPath(context.Background(), proj, ev, snap, gate)
	if res.summary == "" || containsPhoneRequired(res.summary) {
		t.Fatalf("expected desk path without phone setup error, got %q", res.summary)
	}
	done <- struct{}{}
}

func containsPhoneRequired(s string) bool {
	return strings.Contains(s, "没有选择跑自动化测试的手机") ||
		strings.Contains(s, "未配置测试 App")
}