// Package reports writes a readable HTML page for a finished in-app model
// run and serves it on the remote MCP listener.
package reports

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Step is one line of a run's timeline.
type Step struct {
	At               time.Time
	Tool             string
	Intent           string
	Status           string
	Output           string
	Skill            bool
}

// Input is what a finished run records.
type Input struct {
	ID        string
	Prompt    string
	Status    string
	Summary   string
	Verdict   string // pass, fail, or empty when the run did not say
	Started   time.Time
	Ended     time.Time
	Elapsed   time.Duration
	Steps     []Step
	Shots     []string // files to copy in, when they exist
	Artifacts []string
	Skills    []string
	Extra     string // more plain text, such as a second run's summary
}

// Link is where a browser opens the report.
type Link struct {
	URL   string
	Token string
	Dir   string
}

// Store keeps reports under a directory. Each report has an unguessable
// token so a browser can open it without the agent token.
type Store struct {
	dir string

	mu     sync.Mutex
	tokens map[string]string
	bearer string
}

// Open reads tokens already written under dir. A missing directory is
// created on the first report.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, tokens: map[string]string{}}
	if dir == "" {
		return s, nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "token"))
		if err != nil {
			continue
		}
		if tok := strings.TrimSpace(string(b)); tok != "" {
			s.tokens[e.Name()] = tok
		}
	}
	return s, nil
}

// SetBearer is the agent token Handler also accepts.
func (s *Store) SetBearer(token string) {
	s.mu.Lock()
	s.bearer = token
	s.mu.Unlock()
}

// Write renders id and returns the path of its page. The same id keeps
// its token, so a later status call returns the same URL.
func (s *Store) Write(base string, in Input) (Link, error) {
	if strings.TrimSpace(in.ID) == "" {
		return Link{}, fmt.Errorf("reports: empty id")
	}
	id := safeID(in.ID)
	if in.Verdict == "" {
		in.Verdict = Verdict(in.Summary)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tok := s.tokens[id]
	if tok == "" {
		tok = newToken()
		s.tokens[id] = tok
	}
	dir := ""
	if s.dir != "" {
		dir = filepath.Join(s.dir, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Link{}, err
		}
		shots := copyShots(dir, in.Shots)
		page := pageData{Input: in, Shots: shots, When: time.Now()}
		var buf strings.Builder
		if err := pageTmpl.Execute(&buf, page); err != nil {
			return Link{}, err
		}
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(buf.String()), 0o644); err != nil {
			return Link{}, err
		}
		if err := os.WriteFile(filepath.Join(dir, "token"), []byte(tok+"\n"), 0o600); err != nil {
			return Link{}, err
		}
	}
	return Link{URL: reportURL(base, id, tok), Token: tok, Dir: dir}, nil
}

// Handler serves /reports/<id>/ and the files beside the page.
// A request needs the agent token or the report's own token (?t=).
func (s *Store) Handler() http.Handler {
	return http.HandlerFunc(s.serve)
}

func (s *Store) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	id, rest, ok := splitReport(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !s.allowed(r, id) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="pinky"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if s.dir == "" {
		http.NotFound(w, r)
		return
	}
	if rest == "" || rest == "index.html" {
		rest = "index.html"
	}
	if rest == "token" || strings.Contains(rest, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.dir, id, filepath.FromSlash(rest))
	root := filepath.Join(s.dir, id)
	if !strings.HasPrefix(full, root+string(os.PathSeparator)) && full != root {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, full)
}

func (s *Store) allowed(r *http.Request, id string) bool {
	s.mu.Lock()
	tok := s.tokens[id]
	bearer := s.bearer
	s.mu.Unlock()
	if q := r.URL.Query().Get("t"); q != "" && tok != "" && subtle.ConstantTimeCompare([]byte(q), []byte(tok)) == 1 {
		return true
	}
	auth := r.Header.Get("Authorization")
	scheme, got, ok := strings.Cut(auth, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || bearer == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(bearer)) == 1
}

func splitReport(p string) (id, rest string, ok bool) {
	p = path.Clean("/" + p)
	const prefix = "/reports/"
	if !strings.HasPrefix(p, prefix) {
		return "", "", false
	}
	rest = strings.TrimPrefix(p, prefix)
	id, rest, _ = strings.Cut(rest, "/")
	if id == "" || id == "." || strings.Contains(id, "..") {
		return "", "", false
	}
	return id, rest, true
}

func reportURL(base, id, tok string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:7465"
	}
	return base + "/reports/" + id + "/?t=" + tok
}

func safeID(id string) string {
	id = strings.TrimSpace(id)
	var b strings.Builder
	for _, r := range id {
		if r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "report"
	}
	return b.String()
}

func newToken() string {
	var b [18]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(b[:])
}

func copyShots(dir string, paths []string) []string {
	shots := filepath.Join(dir, "shots")
	var names []string
	seen := map[string]bool{}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if err := os.MkdirAll(shots, 0o755); err != nil {
			continue
		}
		name := fmt.Sprintf("%d%s", len(names)+1, filepath.Ext(p))
		if err := copyFile(p, filepath.Join(shots, name)); err != nil {
			continue
		}
		names = append(names, name)
	}
	return names
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

var verdictRE = regexp.MustCompile(`(?i)(?:verdict|result|结论|结果)\s*[:：]\s*(pass|fail|passed|failed|通过|失败|不通过)`)

// Verdict reads an explicit pass or fail from a summary. Empty means the
// run did not say.
func Verdict(summary string) string {
	m := verdictRE.FindStringSubmatch(summary)
	if len(m) < 2 {
		return ""
	}
	switch strings.ToLower(m[1]) {
	case "pass", "passed", "通过":
		return "pass"
	default:
		return "fail"
	}
}

type pageData struct {
	Input
	Shots []string
	When  time.Time
}

func (p pageData) Timing() string {
	if p.Started.IsZero() && p.Ended.IsZero() {
		if p.Elapsed > 0 {
			return p.Elapsed.Round(time.Millisecond).String()
		}
		return ""
	}
	var b strings.Builder
	if !p.Started.IsZero() {
		b.WriteString(p.Started.Format(time.RFC3339))
	}
	if !p.Ended.IsZero() {
		if b.Len() > 0 {
			b.WriteString(" → ")
		}
		b.WriteString(p.Ended.Format(time.RFC3339))
	}
	if p.Elapsed > 0 {
		fmt.Fprintf(&b, " (%s)", p.Elapsed.Round(time.Millisecond))
	}
	return b.String()
}

func (p pageData) VerdictLabel() string {
	switch p.Verdict {
	case "pass":
		return "Pass"
	case "fail":
		return "Fail"
	default:
		return ""
	}
}

var pageTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"skillSteps": func(steps []Step) []Step {
		var out []Step
		for _, s := range steps {
			if s.Skill || strings.HasPrefix(s.Tool, "skill_") {
				out = append(out, s)
			}
		}
		return out
	},
}).Parse(`<!DOCTYPE html>
<html lang="zh-Hans">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.ID}} · OhoPinky</title>
<style>
  :root { color-scheme: light; }
  body { margin: 0; font: 16px/1.5 "Iowan Old Style", Palatino, "Songti SC", serif; color: #1c1915; background: #f6f3ec; }
  main { max-width: 880px; margin: 0 auto; padding: 32px 20px 64px; }
  h1 { font-size: 28px; margin: 0 0 8px; letter-spacing: -0.02em; }
  h2 { font-size: 18px; margin: 28px 0 8px; }
  .meta { color: #5c564c; font-family: ui-sans-serif, system-ui, sans-serif; font-size: 14px; }
  .pill { display: inline-block; padding: 2px 10px; border-radius: 999px; font-family: ui-sans-serif, system-ui, sans-serif; font-size: 13px; background: #e7e1d6; }
  .pass { background: #d9ead3; color: #1e4d2b; }
  .fail { background: #f6d4d4; color: #6e1d1d; }
  pre, .box { white-space: pre-wrap; word-break: break-word; background: #fff; border: 1px solid #e4dccf; border-radius: 12px; padding: 14px 16px; }
  ol { padding-left: 1.2em; }
  li { margin: 8px 0; }
  .tool { font-family: ui-monospace, monospace; font-size: 13px; }
  img.shot { max-width: 100%; border-radius: 12px; border: 1px solid #e4dccf; background: #fff; }
  a { color: #1d4e89; }
  figure { margin: 12px 0; }
</style>
</head>
<body>
<main>
  <p class="meta">OhoPinky</p>
  <h1>{{.ID}}</h1>
  <p class="meta">
    <span class="pill">{{.Status}}</span>
    {{if .VerdictLabel}} <span class="pill {{.Verdict}}">{{.VerdictLabel}}</span>{{end}}
    {{if .Timing}}<br>{{.Timing}}{{end}}
  </p>
  <h2>Task</h2>
  <div class="box">{{.Prompt}}</div>
  {{if .Summary}}<h2>Summary</h2><div class="box">{{.Summary}}</div>{{end}}
  {{if .Extra}}<h2>More</h2><div class="box">{{.Extra}}</div>{{end}}
  {{if .Skills}}<h2>Skills</h2><ul>{{range .Skills}}<li class="tool">{{.}}</li>{{end}}</ul>{{end}}
  {{if .Steps}}<h2>Timeline</h2><ol>{{range .Steps}}<li><span class="tool">{{.Tool}}</span> {{.Status}}{{if .Intent}} — {{.Intent}}{{end}}{{if .Output}}<pre>{{.Output}}</pre>{{end}}</li>{{end}}</ol>{{end}}
  {{$skills := skillSteps .Steps}}{{if $skills}}<h2>Skill calls</h2><ul>{{range $skills}}<li><span class="tool">{{.Tool}}</span> {{.Intent}} {{.Output}}</li>{{end}}</ul>{{end}}
  {{if .Shots}}<h2>Screenshots</h2>{{range .Shots}}<figure><img class="shot" alt="screenshot" src="shots/{{.}}"><figcaption class="meta"><a href="shots/{{.}}">shots/{{.}}</a></figcaption></figure>{{end}}{{end}}
  {{if .Artifacts}}<h2>Artifacts</h2><ul>{{range .Artifacts}}<li class="tool">{{.}}</li>{{end}}</ul>{{end}}
</main>
</body>
</html>
`))
