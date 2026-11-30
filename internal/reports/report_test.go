package reports

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReportURLAndAuth(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	shot := filepath.Join(t.TempDir(), "screen.png")
	if err := os.WriteFile(shot, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	link, err := st.Write("http://127.0.0.1:7465", Input{
		ID: "task 1", Prompt: "Open the lock", Status: "done",
		Summary: "verdict: pass\nUnlocked.", Started: time.Now().Add(-time.Second), Ended: time.Now(),
		Steps: []Step{{Tool: "skill_run", Intent: "test-case-rag-plan", Status: "settled", Output: "ok", Skill: true}},
		Shots: []string{shot},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(link.URL, "/reports/task1/?t=") {
		t.Fatalf("url %s", link.URL)
	}
	page, err := os.ReadFile(filepath.Join(link.Dir, "index.html"))
	if err != nil || !strings.Contains(string(page), "Open the lock") || !strings.Contains(string(page), "Pass") || !strings.Contains(string(page), "skill_run") {
		t.Fatalf("page: %v %s", err, page)
	}
	st.SetBearer("agent-token")
	srv := httptest.NewServer(st.Handler())
	defer srv.Close()
	get := func(path, auth string) int {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	path := "/reports/task1/"
	if get(path, "") != http.StatusUnauthorized {
		t.Fatal("open without a token")
	}
	if get(path, "Bearer nope") != http.StatusUnauthorized {
		t.Fatal("wrong bearer")
	}
	if get(path, "Bearer agent-token") != http.StatusOK {
		t.Fatal("bearer")
	}
	tok := strings.TrimPrefix(link.URL, "http://127.0.0.1:7465/reports/task1/?t=")
	if get(path+"?t="+tok, "") != http.StatusOK {
		t.Fatal("report token")
	}
	again, err := st.Write("http://127.0.0.1:7465", Input{ID: "task 1", Prompt: "Open the lock", Status: "cancelled", Summary: "stopped"})
	if err != nil || again.URL != link.URL {
		t.Fatalf("token changed: %s %s %v", link.URL, again.URL, err)
	}
}

func TestVerdict(t *testing.T) {
	if Verdict("结果：通过") != "pass" || Verdict("verdict: fail") != "fail" || Verdict("nothing") != "" {
		t.Fatal(Verdict("结果：通过"), Verdict("verdict: fail"))
	}
}
