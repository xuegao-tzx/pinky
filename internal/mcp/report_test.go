package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/reports"
)

func TestStructuredTaskReportURL(t *testing.T) {
	st, err := reports.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.SetBearer("tok")
	srv := httptest.NewServer(st.Handler())
	defer srv.Close()
	s := &Server{}
	s.SetReports(st, func() string { return srv.URL })
	running := s.structuredTask(Task{ID: "run1", Task: "look", Summary: "still going"})
	if strings.Contains(running, "report_url:") {
		t.Fatalf("running task has a report:\n%s", running)
	}
	done := s.structuredTask(Task{
		ID: "run1", Task: "Open the lock", Summary: "verdict: pass",
		End: "done", Ended: time.Now(), Started: time.Now().Add(-time.Second),
		Log: []TaskStep{{Tool: "skill_run", Intent: "riding-tools", Status: "settled", Output: "ok"}},
	})
	if !strings.Contains(done, "report_url: "+srv.URL+"/reports/run1/?t=") {
		t.Fatalf("result:\n%s", done)
	}
	line := ""
	for _, l := range strings.Split(done, "\n") {
		if strings.HasPrefix(l, "report_url: ") {
			line = strings.TrimPrefix(l, "report_url: ")
		}
	}
	req, _ := http.NewRequest(http.MethodGet, line, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("report %d", res.StatusCode)
	}
}
