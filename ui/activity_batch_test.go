package ui

import (
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/gateway"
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