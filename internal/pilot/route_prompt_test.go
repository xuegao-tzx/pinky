package pilot

import (
	"net/http"
	"strings"
	"testing"
)

func TestAppsInFirstMessage(t *testing.T) {
	h := newHarness(t)
	h.r.opt.RoutePrompt = func() string {
		return "<apps>\n- id: HelloBike\n  name: HelloBike\n  package: com.jingyao.easybike\n  protocols:\n  - ride: hellobike://ride\n</apps>"
	}
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			for _, want := range []string{"<apps>", "id: HelloBike", "package: com.jingyao.easybike", "hellobike://ride"} {
				if !strings.Contains(last, want) {
					t.Errorf("first message lacks %q:\n%s", want, last)
				}
			}
			return message("tool_use", 100, use("f1", finishName, map[string]any{"outcome": "done", "summary": "ok"}))
		},
	}
	if st := h.run(t, Config{}, "Open the app"); st.End != Done {
		t.Fatalf("%s %s", st.End, st.Summary)
	}
}
