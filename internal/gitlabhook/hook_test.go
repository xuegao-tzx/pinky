package gitlabhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/reports"
)

const runnerFixture = `{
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

// realMRHook is a Merge Request Hook in the shape GitLab posts: state
// opened, action update, with a changes object. It has no webhook secret
// and no access token.
func realMRHook(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/merge_request_hook.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMergeRequestHookTriggers(t *testing.T) {
	body := realMRHook(t)
	ev, err := Parse([]byte(body), "Merge Request Hook", "")
	if err != nil {
		t.Fatal(err)
	}
	if ev.ProjectID != 9348 || ev.Path != "Warrior/AppHelloMiniBrand" || ev.IID != 7058 || ev.Action != "update" || ev.Title != "feat: 仅供测试，请勿合并" {
		t.Fatalf("parsed: %+v", ev)
	}
	if !ev.ShouldRun() {
		t.Fatal("an update of an open merge request did not run")
	}
	for _, action := range []string{"open", "reopen"} {
		alt := strings.Replace(body, `"action": "update"`, `"action": "`+action+`"`, 1)
		got, err := Parse([]byte(alt), "Merge Request Hook", "")
		if err != nil || !got.ShouldRun() {
			t.Fatalf("%s should run: %+v %v", action, got, err)
		}
	}
	for _, action := range []string{"close", "merge"} {
		alt := strings.Replace(body, `"action": "update"`, `"action": "`+action+`"`, 1)
		got, err := Parse([]byte(alt), "Merge Request Hook", "")
		if err != nil || got.ShouldRun() {
			t.Fatalf("%s should not run: %+v %v", action, got, err)
		}
	}

	projects, err := Open(t.TempDir() + "/cr.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := projects.SetGitLab("https://gitlab.example.com", "test-token"); err != nil {
		t.Fatal(err)
	}
	proj, err := projects.Add(Draft{Project: "Warrior/AppHelloMiniBrand", CodeReview: true})
	if err != nil {
		t.Fatal(err)
	}
	gotEv := make(chan Event, 4)
	h := &Handler{Projects: projects, Process: func(_ context.Context, _ Project, ev Event) {
		gotEv <- ev
	}}
	srv := httptest.NewServer(h)
	defer srv.Close()
	post := func(token, payload, event string) (int, string, time.Duration) {
		req, err := http.NewRequest(http.MethodPost, srv.URL+HookPath, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Gitlab-Event", event)
		if token != "" {
			req.Header.Set("X-Gitlab-Token", token)
		}
		t0 := time.Now()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), time.Since(t0)
	}
	if code, _, _ := post("nope", body, "Merge Request Hook"); code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", code)
	}
	code, text, d := post(proj.Secret, body, "Merge Request Hook")
	if code != http.StatusOK || !strings.Contains(text, "accepted") {
		t.Fatalf("ack %d %q", code, text)
	}
	if d > 2*time.Second {
		t.Fatalf("ack took %s, want well under 10s", d)
	}
	select {
	case ran := <-gotEv:
		if ran.IID != 7058 || ran.Path != "Warrior/AppHelloMiniBrand" || ran.Action != "update" {
			t.Fatalf("ran: %+v", ran)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("work did not start after the ack")
	}
	code, text, _ = post(proj.Secret, body, "Merge Request Hook")
	if code != http.StatusOK || !strings.Contains(text, "duplicate") {
		t.Fatalf("retry %d %q", code, text)
	}
	note := `{"object_kind":"note","project":{"id":9348,"path_with_namespace":"Warrior/AppHelloMiniBrand"},"object_attributes":{"noteable_type":"MergeRequest","iid":7058}}`
	if code, text, _ = post(proj.Secret, note, "Note Hook"); code != 200 || !strings.Contains(text, "ignored") {
		t.Fatalf("note %d %q", code, text)
	}
	for _, action := range []string{"close", "merge"} {
		alt := strings.Replace(body, `"action": "update"`, `"action": "`+action+`"`, 1)
		if code, text, _ = post(proj.Secret, alt, "Merge Request Hook"); code != 200 || !strings.Contains(text, "ignored") {
			t.Fatalf("%s %d %q", action, code, text)
		}
	}
}

type fakeTasks struct {
	ran string
}

func (f *fakeTasks) Run(req mcp.TaskRequest) (mcp.Task, error) {
	f.ran = req.Task
	sum := "verdict: pass\nflow: unlock: pass\ncase: gen: pass"
	if req.DeskReview {
		sum = "verdict: pass\nreview complete"
	}
	return mcp.Task{ID: "t1", Task: req.Task, Ended: time.Now(), End: "done", Summary: sum}, nil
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
	proj := Project{ID: "p1", BaseURL: gl.URL, Project: "group/app", Token: "glpat-test", Secret: "sek", AutoTest: true, AppID: "Hello", RequiredFlows: "unlock", Devices: []string{"pixel"}}
	ev, err := Parse([]byte(runnerFixture), "Merge Request Hook", "")
	if err != nil {
		t.Fatal(err)
	}
	tasks := &fakeTasks{}
	(&Runner{
		Tasks: tasks, Skills: testSkillLibrary(t), Reports: rep, Projects: projects,
		Phone:  func() string { return "pixel" },
		Phones: func() []Handset { return []Handset{{ID: "pixel", Name: "Pixel", Online: true}} },
		Origin: func() string { return "http://10.0.0.8:7465" },
		Checkout: func(_ context.Context, _ *Client, _ Event, dir string) error {
			return os.MkdirAll(dir, 0o755)
		},
	}).Handle(context.Background(), proj, ev)
	if !strings.Contains(tasks.ran, "Add unlock") || !strings.Contains(tasks.ran, "Required flows") || !strings.Contains(tasks.ran, "Checked-out repository") {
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
	if !strings.Contains(joined, "http://10.0.0.8:7465/reports/") || !strings.Contains(joined, "verdict: pass") || !strings.Contains(joined, "自动化测试") {
		t.Fatalf("note: %s", joined)
	}
	if len(projects.Recent()) != 1 {
		t.Fatalf("runs: %+v", projects.Recent())
	}
	_ = gateway.AgentInfo{}
}
