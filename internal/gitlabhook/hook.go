package gitlabhook

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// Event is a GitLab webhook reduced to what a run needs.
type Event struct {
	Kind        string
	Header      string
	Action      string
	ProjectID   int
	Path        string
	IID         int
	Title       string
	Description string
	URL         string
	SHA         string
	UUID        string
}

// DedupeKey is the event UUID, or the project, merge request, action and commit.
func (e Event) DedupeKey() string {
	if e.UUID != "" {
		return e.UUID
	}
	return strings.Join([]string{
		itoa(e.ProjectID), itoa(e.IID), strings.ToLower(e.Action), e.SHA,
	}, ":")
}

// ShouldRun reports whether this delivery starts a review or a test.
// Note hooks are ignored, and so are close and merge.
func (e Event) ShouldRun() bool {
	kind := strings.ToLower(e.Kind)
	header := strings.ToLower(e.Header)
	if kind == "note" || strings.Contains(header, "note") {
		return false
	}
	if kind != "merge_request" && !strings.Contains(header, "merge request") {
		return false
	}
	switch strings.ToLower(e.Action) {
	case "open", "reopen", "update":
		return true
	default:
		return false
	}
}

// Handler answers GitLab at once and then runs Process.
type Handler struct {
	Projects *Projects
	Process  func(ctx context.Context, p Project, ev Event)
	Log      *slog.Logger
}

// ServeHTTP checks X-Gitlab-Token, writes 200, and processes in the background.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if h.Projects == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	proj, ok := h.Projects.BySecret(r.Header.Get("X-Gitlab-Token"))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ev, err := Parse(body, r.Header.Get("X-Gitlab-Event"), r.Header.Get("X-Gitlab-Event-UUID"))
	if err != nil {
		http.Error(w, "bad payload", http.StatusBadRequest)
		return
	}
	if !sameProject(proj.Project, ev.Path) {
		writeOK(w, "ignored\n")
		return
	}
	if !ev.ShouldRun() {
		writeOK(w, "ignored\n")
		return
	}
	if !h.Projects.Claim(ev.DedupeKey()) {
		writeOK(w, "duplicate\n")
		return
	}
	writeOK(w, "accepted\n")
	if h.Process == nil {
		return
	}
	go h.Process(context.Background(), proj, ev)
}

func writeOK(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func sameProject(configured, payload string) bool {
	c := strings.ToLower(NormalizeProject("", configured))
	p := strings.ToLower(strings.Trim(payload, "/"))
	if c == "" || p == "" {
		return true
	}
	return c == p || strings.HasSuffix(c, "/"+p) || strings.HasSuffix(p, "/"+c)
}

// Parse reads a classic GitLab webhook body.
func Parse(body []byte, eventHeader, uuid string) (Event, error) {
	var raw struct {
		ObjectKind string `json:"object_kind"`
		Project    struct {
			ID                int    `json:"id"`
			PathWithNamespace string `json:"path_with_namespace"`
		} `json:"project"`
		ObjectAttributes struct {
			IID         int    `json:"iid"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Action      string `json:"action"`
			URL         string `json:"url"`
			LastCommit  struct {
				ID string `json:"id"`
			} `json:"last_commit"`
		} `json:"object_attributes"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Event{}, err
	}
	return Event{
		Kind:        raw.ObjectKind,
		Header:      eventHeader,
		Action:      raw.ObjectAttributes.Action,
		ProjectID:   raw.Project.ID,
		Path:        raw.Project.PathWithNamespace,
		IID:         raw.ObjectAttributes.IID,
		Title:       raw.ObjectAttributes.Title,
		Description: raw.ObjectAttributes.Description,
		URL:         raw.ObjectAttributes.URL,
		SHA:         raw.ObjectAttributes.LastCommit.ID,
		UUID:        strings.TrimSpace(uuid),
	}, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
