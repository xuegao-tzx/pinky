package gitlabhook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Client calls one GitLab project's API. Token is sent as PRIVATE-TOKEN
// and is not included in errors.
type Client struct {
	Base    string
	Project string
	Token   string
	HTTP    *http.Client
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url(path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", c.Token)
	res, err := c.client().Do(req)
	if err != nil {
		return redactErr(err, c.Token)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("gitlab: %s: %s", path, res.Status)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

func (c *Client) url(path string) string {
	base := strings.TrimRight(c.Base, "/")
	id := url.PathEscape(c.Project)
	return base + "/api/v4/projects/" + id + path
}

// Snapshot is the merge request text a run gives the model.
type Snapshot struct {
	Title       string
	Description string
	URL         string
	Commits     string
	Diff        string
	Issues      string
}

// Load reads the merge request, its commits, its diff and linked issues.
func (c *Client) Load(ctx context.Context, iid int, fallback Event) (Snapshot, error) {
	s := Snapshot{Title: fallback.Title, Description: fallback.Description, URL: fallback.URL}
	if c.Token == "" {
		return s, nil
	}
	var mr struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		WebURL      string `json:"web_url"`
	}
	if err := c.get(ctx, fmt.Sprintf("/merge_requests/%d", iid), &mr); err != nil {
		return s, err
	}
	if mr.Title != "" {
		s.Title = mr.Title
	}
	if mr.Description != "" {
		s.Description = mr.Description
	}
	if mr.WebURL != "" {
		s.URL = mr.WebURL
	}
	var commits []struct {
		Title   string `json:"title"`
		Message string `json:"message"`
		ID      string `json:"id"`
	}
	if err := c.get(ctx, fmt.Sprintf("/merge_requests/%d/commits", iid), &commits); err == nil {
		var b strings.Builder
		for _, cm := range commits {
			fmt.Fprintf(&b, "- %s %s\n", short(cm.ID), one(cm.Title))
		}
		s.Commits = strings.TrimRight(b.String(), "\n")
	}
	var changes struct {
		Changes []struct {
			OldPath string `json:"old_path"`
			NewPath string `json:"new_path"`
			Diff    string `json:"diff"`
		} `json:"changes"`
	}
	if err := c.get(ctx, fmt.Sprintf("/merge_requests/%d/changes", iid), &changes); err == nil {
		var b strings.Builder
		for _, ch := range changes.Changes {
			fmt.Fprintf(&b, "--- %s\n%s\n", ch.NewPath, ch.Diff)
			if b.Len() > 60_000 {
				b.WriteString("\n[diff truncated]\n")
				break
			}
		}
		s.Diff = b.String()
	}
	s.Issues = c.issues(ctx, s.Description)
	return s, nil
}

var issueRef = regexp.MustCompile(`(?:issues/|#)(\d+)`)

func (c *Client) issues(ctx context.Context, description string) string {
	seen := map[string]bool{}
	var b strings.Builder
	n := 0
	for _, m := range issueRef.FindAllStringSubmatch(description, -1) {
		if n >= 5 || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		var issue struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if err := c.get(ctx, "/issues/"+m[1], &issue); err != nil {
			continue
		}
		n++
		fmt.Fprintf(&b, "#%s %s\n%s\n\n", m[1], one(issue.Title), trim(issue.Description, 2000))
	}
	return strings.TrimRight(b.String(), "\n")
}

// PostNote comments on the merge request.
func (c *Client) PostNote(ctx context.Context, iid int, body string) error {
	if strings.TrimSpace(c.Token) == "" {
		return fmt.Errorf("gitlab: no token")
	}
	form := url.Values{"body": {body}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(fmt.Sprintf("/merge_requests/%d/notes", iid)), strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", c.Token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.client().Do(req)
	if err != nil {
		return redactErr(err, c.Token)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("gitlab: note: %s", res.Status)
	}
	return nil
}

func redactErr(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), token, "[redacted]"))
}

func one(s string) string { return strings.Join(strings.Fields(s), " ") }

func short(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
