package gitlabhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/reports"
	"github.com/DIYgod/pinky/internal/skills"
)

func testSkillLibrary(t *testing.T) *skills.Library {
	t.Helper()
	root := t.TempDir()
	mk := func(id string) string {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# "+id+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	lib, err := skills.Open(filepath.Join(root, "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"code-review-tool", "test-case-rag-plan", "riding-tools"} {
		if err := lib.Import(mk(id)); err != nil {
			t.Fatal(err)
		}
	}
	return lib
}

type gateTasks struct {
	mu      sync.Mutex
	peak    int
	inRun   int
	release chan struct{}
	done    chan struct{}
}

func newGateTasks() *gateTasks {
	return &gateTasks{release: make(chan struct{}), done: make(chan struct{}, 1)}
}

func (g *gateTasks) Run(req mcp.TaskRequest) (mcp.Task, error) {
	g.mu.Lock()
	g.inRun++
	if g.inRun > g.peak {
		g.peak = g.inRun
	}
	g.mu.Unlock()
	<-g.release
	g.mu.Lock()
	g.inRun--
	g.mu.Unlock()
	sum := "verdict: pass\nflow: unlock: pass\ncase: gen: pass"
	switch {
	case req.DeskAutoTest:
		sum = "verdict: pass\ncase: login: pass"
	case req.DeskReview:
		sum = "verdict: pass\nreview ok"
	}
	return mcp.Task{ID: "t-" + req.Device, Task: req.Task, Ended: time.Now(), End: "done", Summary: sum}, nil
}

func (g *gateTasks) Task(string, string) (mcp.Task, bool) { return mcp.Task{}, false }
func (g *gateTasks) List(string) []mcp.Task                { return nil }
func (g *gateTasks) Wait(context.Context, string, string, int) (mcp.Task, error) {
	return mcp.Task{}, nil
}
func (g *gateTasks) Cancel(string, string) (mcp.Task, error) { return mcp.Task{}, nil }
func (g *gateTasks) Steer(string, string, string) (mcp.Task, error) {
	return mcp.Task{}, nil
}

func gitlabNoteServer(t *testing.T, notes *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "glpat-test" {
			http.Error(w, "no", 401)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/notes") && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			*notes = append(*notes, string(b))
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
}

func runnerFixtureEvent(t *testing.T) Event {
	t.Helper()
	ev, err := Parse([]byte(runnerFixture), "Merge Request Hook", "")
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestHandleParallelPaths(t *testing.T) {
	var notes []string
	gl := gitlabNoteServer(t, &notes)
	defer gl.Close()
	rep, err := reports.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projects, err := Open(t.TempDir() + "/cr.json")
	if err != nil {
		t.Fatal(err)
	}
	tasks := newGateTasks()
	ev := runnerFixtureEvent(t)
	proj := Project{
		ID: "p1", BaseURL: gl.URL, Project: "group/app", Token: "glpat-test", Secret: "sek",
		CodeReview: true, AutoTest: true, AppID: "Hello", RequiredFlows: "unlock", Devices: []string{"pixel"},
	}
	runner := &Runner{
		Tasks: tasks, Skills: testSkillLibrary(t), Reports: rep, Projects: projects,
		Phones: func() []Handset { return []Handset{{ID: "pixel", Name: "Pixel", Online: true}} },
		Origin: func() string { return "http://10.0.0.8:7465" },
		Checkout: func(_ context.Context, _ *Client, _ Event, dir string) error {
			return os.MkdirAll(dir, 0o755)
		},
	}
	done := make(chan struct{})
	go func() {
		runner.Handle(context.Background(), proj, ev)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tasks.mu.Lock()
		p := tasks.peak
		tasks.mu.Unlock()
		if p >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	tasks.mu.Lock()
	peak := tasks.peak
	tasks.mu.Unlock()
	if peak < 2 {
		t.Fatalf("expected overlapping model tasks, peak=%d", peak)
	}
	close(tasks.release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handle did not finish")
	}
	if len(notes) != 2 {
		t.Fatalf("notes: %d", len(notes))
	}
	decoded := make([]string, len(notes))
	for i, n := range notes {
		d, err := url.QueryUnescape(n)
		if err != nil {
			t.Fatal(err)
		}
		decoded[i] = d
	}
	var crURL, testURL bool
	for _, n := range decoded {
		if strings.Contains(n, "代码 CR") && strings.Contains(n, "/reports/") && strings.Contains(n, "-cr") {
			crURL = true
		}
		if strings.Contains(n, "自动化测试") && strings.Contains(n, "/reports/") && strings.Contains(n, "-autotest") {
			testURL = true
		}
		if strings.Contains(n, "glpat-test") || strings.Contains(n, "sek") {
			t.Fatalf("secret leaked: %s", n)
		}
	}
	if !crURL || !testURL {
		t.Fatalf("distinct report urls missing: %+v", decoded)
	}
	if len(projects.Recent()) != 2 {
		t.Fatalf("runs: %+v", projects.Recent())
	}
	_ = gateway.AgentInfo{}
}

func TestHandleSinglePathNotes(t *testing.T) {
	ev := runnerFixtureEvent(t)
	rep, err := reports.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projects, err := Open(t.TempDir() + "/cr.json")
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://10.0.0.8:7465"
	runCommon := func(proj Project) string {
		var notes []string
		gl := gitlabNoteServer(t, &notes)
		defer gl.Close()
		proj.BaseURL = gl.URL
		proj.Token = "glpat-test"
		fake := &fakeTasks{}
		(&Runner{
			Tasks: fake, Skills: testSkillLibrary(t), Reports: rep, Projects: projects,
			Phones: func() []Handset { return []Handset{{ID: "pixel", Online: true}} },
			Origin: func() string { return origin },
			Checkout: func(_ context.Context, _ *Client, _ Event, dir string) error {
				return os.MkdirAll(dir, 0o755)
			},
		}).Handle(context.Background(), proj, ev)
		if len(notes) != 1 {
			t.Fatalf("note count %d", len(notes))
		}
		decoded, err := url.QueryUnescape(notes[0])
		if err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	cr := runCommon(Project{ID: "p1", Project: "group/app", CodeReview: true})
	if !strings.Contains(cr, "代码 CR") {
		t.Fatalf("cr only: %s", cr)
	}
	auto := runCommon(Project{ID: "p1", Project: "group/app", AutoTest: true, AppID: "Hello", Devices: []string{"pixel"}})
	if !strings.Contains(auto, "自动化测试") {
		t.Fatalf("auto only: %s", auto)
	}
}

func TestAutoTestRagPlanProblem(t *testing.T) {
	if autoTestRagPlanProblem(nil) == "" {
		t.Fatal("nil library")
	}
	lib := &skills.Library{}
	if autoTestRagPlanProblem(lib) == "" {
		t.Fatal("empty library")
	}
}

func TestHandleOnePathFailsOtherRuns(t *testing.T) {
	var notes []string
	gl := gitlabNoteServer(t, &notes)
	defer gl.Close()
	rep, err := reports.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ev := runnerFixtureEvent(t)
	proj := Project{
		ID: "p1", BaseURL: gl.URL, Project: "group/app", Token: "glpat-test",
		CodeReview: true, AutoTest: true, AppID: "Hello", RequiredFlows: "unlock", Devices: []string{"pixel"},
	}
	tasks := &fakeTasks{}
	(&Runner{
		Tasks: tasks, Reports: rep,
		Phones: func() []Handset { return []Handset{{ID: "pixel", Online: true}} },
		Origin: func() string { return "http://127.0.0.1:7465" },
		Checkout: func(_ context.Context, _ *Client, _ Event, dir string) error {
			return os.MkdirAll(dir, 0o755)
		},
	}).Handle(context.Background(), proj, ev)
	if len(notes) != 2 {
		t.Fatalf("notes: %d", len(notes))
	}
	var crFail, autoRun bool
	for _, raw := range notes {
		n, _ := url.QueryUnescape(raw)
		if strings.Contains(n, "代码 CR") && strings.Contains(n, "没有可用的 CR 技能") {
			crFail = true
		}
		if strings.Contains(n, "自动化测试") && strings.Contains(n, "verdict: pass") {
			autoRun = true
		}
	}
	if !crFail || !autoRun {
		t.Fatalf("want cr skill failure and auto success: %+v", notes)
	}
}

func TestAutoTestPromptRequiresBoth(t *testing.T) {
	s := promptForAutoTest(Project{RequiredFlows: "unlock", AutoTest: true, AppIDs: []string{"com.app"}},
		Event{IID: 1}, Snapshot{Title: "t"}, []string{"test-case-rag-plan", "riding-tools"}, nil,
		"/work/mr", "")
	if !strings.Contains(s, "You must do both") || !strings.Contains(s, "/work/mr") ||
		!strings.Contains(s, "test-case-rag-plan") || !strings.Contains(s, "case:") ||
		!strings.Contains(s, "simulator") || !strings.Contains(s, "###") {
		t.Fatalf("prompt:\n%s", s)
	}
	warn := "test-case-rag-plan 未启用"
	s2 := promptForAutoTest(Project{RequiredFlows: "unlock"}, Event{IID: 1}, Snapshot{}, nil, nil, "/work", warn)
	if !strings.Contains(s2, warn) || !strings.Contains(s2, "Still run every required flow") {
		t.Fatalf("rag warn prompt:\n%s", s2)
	}
}