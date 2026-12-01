package pilot

import (
	"strings"
	"testing"
)

func TestLeftOutHidesPilotReservedTools(t *testing.T) {
	for _, n := range []string{
		"phone_connect", "phone_release", "phone_device", "phone_logs",
		"phone_task_run", "phone_task_status", "phone_task_wait", "phone_task_cancel",
		"phone_task_list", "phone_task_steer",
		"run_agent_task", "agent_task_status", "agent_task_wait", "agent_task_cancel",
	} {
		if !leftOut[n] {
			t.Errorf("%s not in leftOut", n)
		}
	}
	for _, n := range []string{"phone_files", "phone_app"} {
		if leftOut[n] {
			t.Errorf("%s should not be in leftOut", n)
		}
	}
}

func TestDeskToolsExcludesPhoneTools(t *testing.T) {
	all := []tool{
		{name: "skill_list"}, {name: "webview_back"}, {name: finishName},
		{name: "phone_observe"}, {name: "phone_files"}, {name: "phone_app"}, {name: "phone_tap"},
	}
	out := deskTools(all)
	names := map[string]bool{}
	for _, tl := range out {
		names[tl.name] = true
		if strings.HasPrefix(tl.name, "phone_") {
			t.Fatalf("desk review offered %s", tl.name)
		}
	}
	for _, want := range []string{"skill_list", "webview_back", finishName} {
		if !names[want] {
			t.Errorf("no %s in %v", want, names)
		}
	}
}