package ui

import (
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/gitlabhook"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

func TestActivitySelectAllSkipsRunning(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	s := &ta.act
	s.tab = "sessions"
	s.loaded = true
	done := gateway.TaskView{ID: "done", Title: "Done", Started: time.Now(), Ended: time.Now(), State: gateway.TaskStopped}
	running := gateway.TaskView{ID: "running", Title: "Run", Started: time.Now(), State: gateway.TaskWorking}
	s.tasks = []gateway.TaskView{done, running}
	ta.tasks = append([]gateway.TaskView(nil), running)
	s.pickMode = true
	s.picked = map[string]bool{}
	ta.activitySelectAll()
	if s.picked["running"] {
		t.Fatal("running task was selected")
	}
	if !s.picked[done.ID] {
		t.Fatal("finished task should be selected")
	}
}

func TestActivityClearPickOnTabSwitch(t *testing.T) {
	s := &activityState{tab: "sessions", pickMode: true, picked: map[string]bool{"a": true}}
	s.clearBatchPick()
	if s.pickMode || len(s.picked) != 0 {
		t.Fatalf("pick not cleared: mode=%v picked=%v", s.pickMode, s.picked)
	}
}

func TestBatchDeleteIDsOnlyCurrentTab(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	s := &ta.act
	s.tab = "sessions"
	s.loaded = true
	t1 := gateway.TaskView{ID: "sess-1", Title: "One", Started: time.Now(), Ended: time.Now(), State: gateway.TaskStopped}
	s.tasks = []gateway.TaskView{t1}
	s.picked = map[string]bool{t1.ID: true, "cr-only": true}
	ids := ta.batchDeleteIDs()
	if len(ids) != 1 || ids[0] != t1.ID {
		t.Fatalf("ids %v", ids)
	}
}

func TestCRRunRunningNotDeletable(t *testing.T) {
	if gitlabhook.RunDeletable(gitlabhook.Run{Status: "running"}) {
		t.Fatal("running should not delete")
	}
	if !gitlabhook.RunDeletable(gitlabhook.Run{Status: "done"}) {
		t.Fatal("done should delete")
	}
}