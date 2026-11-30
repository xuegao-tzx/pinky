package gitlabhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/reports"
)

const mrFixture = `{
  "object_kind": "merge_request",
  "project": {"id": 15, "path_with_namespace": "group/app"},
  "object_attributes": {
    "iid": 12,
    "title": "Add unlock",
    "description": "Closes #7",
    "action": "open",
    "url": "https://gitlab.example.com/group/app/-/merge_requests/12",
    "last_commit": {"id": "abc123def456"}
  }
}`

func TestWebhookTokenFastAckAndDedupe(t *testing.T) {
	dir := t.TempDir()
	projects, err := Open(dir + "/cr.json")
	if err != nil {
		t.Fatal(err)
	}
	proj, err := projects.Add(Draft{BaseURL: "https://gitlab.example.com", Project: "group/app", Token: "glpat-test", CodeReview: true})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	var once sync.Once
	blocked := make(chan struct{})
	h := &Handler{Projects: projects, Process: func(context.Context, Project, Event) {
		once.Do(func() { close(started) })
		<-blocked
	}}
	srv := httptest.NewServer(h)
	defer srv.Close()
	post := func(token, body, event string) (int, string, time.Duration) {
		req, err := http.NewRequest(http.MethodPost, srv.URL+HookPath, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("X-Gitlab-Token", token)
		}
		req.Header.Set("X-Gitlab-Event", event)
		t0 := time.Now()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), time.Since(t0)
	}
	if code, _, _ := post("nope", mrFixture, "Merge Request Hook"); code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", code)
	}
	code, body, d := post(proj.Secret, mrFixture, "Merge Request Hook")
	if code != http.StatusOK || !strings.Contains(body, "accepted") {
		t.Fatalf("ack %d %q", code, body)
	}
	if d > 2*time.Second {
		t.Fatalf("ack took %s", d)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("work did not start after the ack")
	}
	code, body, _ = post(proj.Secret, mrFixture, "Merge Request Hook")
	if code != http.StatusOK || !strings.Contains(body, "duplicate") {
		t.Fatalf("retry %d %q", code, body)
	}
	close(blocked)
	note := `{"object_kind":"note","project":{"id":15,"path_with_namespace":"group/app"},"object_attributes":{"action":"open","iid":1}}`
	if code, body, _ = post(proj.Secret, note, "Note Hook"); code != 200 || !strings.Contains(body, "ignored") {
		t.Fatalf("note %d %q", code, body)
	}
	closed := strings.Replace(mrFixture, `"action": "open"`, `"action": "close"`, 1)
	if code, body, _ = post(proj.Secret, closed, "Merge Request Hook"); code != 200 || !strings.Contains(body, "ignored") {
		t.Fatalf("close %d %q", code, body)
	}
}

type fakeTasks struct {
	ran string
}

func (f *fakeTasks) Run(req mcp.TaskRequest) (mcp.Task, error) {
	f.ran = req.Task
	return mcp.Task{ID: "t1", Task: req.Task, Ended: time.Now(), End: "done", Summary: "verdict: pass\nflow: unlock: pass"}, nil
}
func (f *fakeTasks) Task(string, string) (mcp.Task, bool) { return mcp.Task{}, false }
func (f *fakeTasks) List(string) []mcp.Task               { return nil }
func (f *fakeTasks) Wait(context.Context, string, string, int) (mcp.Task, error) {
	return mcp.Task{}, nil
}
func (f *fakeTasks) Cancel(string, string) (mcp.Task, error) { return mcp.Task{}, nil }
func (f *fakeTasks) Steer(string, string, string) (mcp.Task, error) {
	return mcp.Task{}, nil
}

func TestRunnerPostsNote(t *testing.T) {
	var notes []string
	gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "glpat-test" {
			http.Error(w, "no", 401)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/notes") && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			notes = append(notes, string(b))
			w.WriteHeader(201)
		case strings.Contains(r.URL.Path, "/merge_requests/12/changes"):
			w.Write([]byte(`{"changes":[{"new_path":"a.go","diff":"@@"}]}`))
		case strings.Contains(r.URL.Path, "/merge_requests/12/commits"):
			w.Write([]byte(`[{"id":"abc123def456","title":"fix"}]`))
		case strings.Contains(r.URL.Path, "/issues/7"):
			w.Write([]byte(`{"title":"Unlock","description":"must pass"}`))
		case strings.Contains(r.URL.Path, "/merge_requests/12"):
			w.Write([]byte(`{"title":"Add unlock","description":"Closes #7","web_url":"https://gitlab.example.com/group/app/-/merge_requests/12"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gl.Close()
	rep, err := reports.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projects, err := Open(t.TempDir() + "/cr.json")
	if err != nil {
		t.Fatal(err)
	}
	proj := Project{ID: "p1", BaseURL: gl.URL, Project: "group/app", Token: "glpat-test", Secret: "sek", CodeReview: true, AutoTest: true, AppID: "Hello", RequiredFlows: "unlock"}
	ev, err := Parse([]byte(mrFixture), "Merge Request Hook", "")
	if err != nil {
		t.Fatal(err)
	}
	tasks := &fakeTasks{}
	(&Runner{
		Tasks: tasks, Reports: rep, Projects: projects,
		Phone:  func() string { return "pixel" },
		Origin: func() string { return "http://10.0.0.8:7465" },
	}).Handle(context.Background(), proj, ev)
	if !strings.Contains(tasks.ran, "Add unlock") || !strings.Contains(tasks.ran, "Required flows") {
		t.Fatalf("task:\n%s", tasks.ran)
	}
	if len(notes) != 1 {
		t.Fatalf("notes: %d", len(notes))
	}
	joined, err := url.QueryUnescape(strings.Join(notes, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(joined, "glpat-test") || strings.Contains(joined, "sek") {
		t.Fatalf("secret leaked: %s", joined)
	}
	if !strings.Contains(joined, "http://10.0.0.8:7465/reports/") || !strings.Contains(joined, "verdict: pass") {
		t.Fatalf("note: %s", joined)
	}
	if len(projects.Recent()) != 1 {
		t.Fatalf("runs: %+v", projects.Recent())
	}
	_ = gateway.AgentInfo{}
}
