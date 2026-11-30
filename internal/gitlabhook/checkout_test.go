package gitlabhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMergeSourceAndCloneURL(t *testing.T) {
	gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/merge_requests/12"):
			w.Write([]byte(`{"source_branch":"feature/x","sha":"abc123def4567890"}`))
		case strings.Contains(r.URL.Path, "group") && strings.Contains(r.URL.Path, "app"):
			w.Write([]byte(`{"http_url_to_repo":"https://gitlab.example.com/group/app.git"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gl.Close()
	c := &Client{Base: gl.URL, Project: "group/app", Token: "tok"}
	branch, sha, err := c.MergeSource(context.Background(), 12)
	if err != nil || branch != "feature/x" || len(sha) < 8 {
		t.Fatalf("source: %q %q %v", branch, sha, err)
	}
	url, err := c.RepoCloneURL(context.Background())
	if err != nil || url != "https://gitlab.example.com/group/app.git" {
		t.Fatalf("clone url: %q %v", url, err)
	}
}