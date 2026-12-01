// Package reports writes a readable HTML page for a finished in-app model
// run and serves it on the remote MCP listener.
package reports

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Report kinds for model HTML generation.
const (
	KindSession  = "session"
	KindCodeCR   = "code_cr"
	KindAutoTest = "auto_test"
)

// HTMLRenderer builds a report page from a finished run.
type HTMLRenderer interface {
	RenderHTML(ctx context.Context, in Input, shotNames []string) (string, error)
}

// Step is one line of a run's timeline.
type Step struct {
	At     time.Time
	Tool   string
	Intent string
	Status string
	Output string
	Skill  bool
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
	// Locale selects report labels: en, zh-Hans, ja.
	Locale string
	// Kind selects the model HTML style: session, code_cr, auto_test.
	Kind string
	// Redact literals replaced with [redacted] in stored HTML.
	Redact []string
}

// Link is where a browser opens the report.
type Link struct {
	URL       string // includes private ?t= token for browser access
	PublicURL string // safe to show in UI and merge request comments
	Token     string
	Dir       string
}

// Store keeps reports under a directory. Each report has an unguessable
// token so a browser can open it without the agent token.
type Store struct {
	dir string

	mu       sync.Mutex
	tokens   map[string]string
	bearer   string
	html     HTMLRenderer
	locale   func() string
	log      *slog.Logger
}

// SetHTMLRenderer configures optional Ask Pinky model HTML generation.
func (s *Store) SetHTMLRenderer(r HTMLRenderer) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.html = r
	s.mu.Unlock()
}

// SetLocale returns the UI locale for reports when Input.Locale is empty.
func (s *Store) SetLocale(fn func() string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.locale = fn
	s.mu.Unlock()
}

// SetLog sets logging for report HTML generation.
func (s *Store) SetLog(l *slog.Logger) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.log = l
	s.mu.Unlock()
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
	plan, err := s.planWrite(id, in)
	if err != nil {
		return Link{}, err
	}
	pageHTML, err := s.renderPage(plan.in, plan.shots)
	if err != nil {
		return Link{}, err
	}
	if err := s.commitWrite(id, plan, pageHTML); err != nil {
		return Link{}, err
	}
	u := reportURL(base, id, plan.tok)
	return Link{URL: u, PublicURL: PublicReportURL(u), Token: plan.tok, Dir: plan.dir}, nil
}

type writePlan struct {
	tok   string
	dir   string
	in    Input
	shots []string
}

func (s *Store) planWrite(id string, in Input) (writePlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok := s.tokens[id]
	if tok == "" {
		tok = newToken()
		s.tokens[id] = tok
	}
	dir := ""
	var shots []string
	if s.dir != "" {
		dir = filepath.Join(s.dir, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return writePlan{}, err
		}
		shots = copyShots(dir, in.Shots)
	}
	return writePlan{tok: tok, dir: dir, in: in, shots: shots}, nil
}

func (s *Store) renderPage(in Input, shots []string) (string, error) {
	s.mu.Lock()
	html := s.html
	localeFn := s.locale
	log := s.log
	s.mu.Unlock()
	return renderPageContent(html, localeFn, log, in, shots)
}

func renderPageContent(html HTMLRenderer, localeFn func() string, log *slog.Logger, in Input, shots []string) (string, error) {
	if strings.TrimSpace(in.Locale) == "" && localeFn != nil {
		in.Locale = strings.TrimSpace(localeFn())
	}
	if in.Locale == "" {
		in.Locale = "en"
	}
	in.Summary = RedactLiterals(in.Summary, in.Redact)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if html != nil {
		raw, err := html.RenderHTML(ctx, in, shots)
		if err != nil && log != nil {
			log.Warn("report html model", "id", in.ID, "err", err)
		} else if raw != "" {
			raw = PrepareModelHTML(raw)
			raw = SanitizeHTML(raw)
			raw = RedactLiterals(raw, in.Redact)
			if HTMLUseful(raw) {
				return FixHiddenLangPanels(raw), nil
			}
			if log != nil {
				log.Warn("report html model", "id", in.ID, "detail", "non-html or too short after sanitize")
			}
		}
	}
	page, err := renderTemplatePage(in, shots)
	if err != nil {
		return "", err
	}
	return FixHiddenLangPanels(page), nil
}

func (s *Store) commitWrite(id string, plan writePlan, pageHTML string) error {
	if plan.dir == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if plan.tok != "" && s.tokens[id] == "" {
		s.tokens[id] = plan.tok
	}
	if err := os.WriteFile(filepath.Join(plan.dir, "index.html"), []byte(pageHTML), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(plan.dir, "token"), []byte(plan.tok+"\n"), 0o600)
}

func renderTemplatePage(in Input, shots []string) (string, error) {
	page := pageData{Input: in, Shots: shots, When: time.Now(), Labels: labelsFor(in.Locale)}
	var buf strings.Builder
	if err := pageTmpl.Execute(&buf, page); err != nil {
		return "", err
	}
	return buf.String(), nil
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
	if rest == "index.html" {
		b, err := os.ReadFile(full)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		page := FixHiddenLangPanels(string(b))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(page)))
			return
		}
		_, _ = io.WriteString(w, page)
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
	if tok == "" {
		return base + "/reports/" + id + "/"
	}
	return base + "/reports/" + id + "/?t=" + tok
}

// AccessURL rebuilds a browser URL with the report token when one exists.
func (s *Store) AccessURL(base, id string) string {
	if s == nil {
		return PublicReportURL(reportURL(base, id, ""))
	}
	s.mu.Lock()
	tok := s.tokens[safeID(id)]
	s.mu.Unlock()
	return reportURL(base, id, tok)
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
	Shots  []string
	When   time.Time
	Labels pageLabels
}

type pageLabels struct {
	Brand, Task, Summary, More, Skills, Timeline, SkillCalls, Screenshots, Artifacts, Pass, Fail string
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
		return p.Labels.Pass
	case "fail":
		return p.Labels.Fail
	default:
		return ""
	}
}

func labelsFor(locale string) pageLabels {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "ja", "ja-jp":
		return pageLabels{
			Brand: "OhoPinky", Task: "タスク", Summary: "概要", More: "追記", Skills: "スキル",
			Timeline: "タイムライン", SkillCalls: "スキル呼び出し", Screenshots: "スクリーンショット",
			Artifacts: "成果物", Pass: "合格", Fail: "不合格",
		}
	case "zh-hans", "zh-cn", "zh":
		return pageLabels{
			Brand: "OhoPinky", Task: "任务", Summary: "摘要", More: "更多", Skills: "技能",
			Timeline: "时间线", SkillCalls: "技能调用", Screenshots: "截图",
			Artifacts: "产物", Pass: "通过", Fail: "未通过",
		}
	default:
		return pageLabels{
			Brand: "OhoPinky", Task: "Task", Summary: "Summary", More: "More", Skills: "Skills",
			Timeline: "Timeline", SkillCalls: "Skill calls", Screenshots: "Screenshots",
			Artifacts: "Artifacts", Pass: "Pass", Fail: "Fail",
		}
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
<html lang="{{.Locale}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.ID}} · {{.Labels.Brand}}</title>
<style>
  :root { color-scheme: light dark; --bg: #f4f6fb; --card: #ffffff; --ink: #0f172a; --muted: #64748b; --line: #e2e8f0; --accent: #2563eb; --pass: #dcfce7; --pass-ink: #166534; --fail: #fee2e2; --fail-ink: #991b1b; }
  @media (prefers-color-scheme: dark) {
    :root { --bg: #0b1220; --card: #111827; --ink: #e5e7eb; --muted: #94a3b8; --line: #1f2937; --accent: #60a5fa; --pass: #14532d; --pass-ink: #bbf7d0; --fail: #7f1d1d; --fail-ink: #fecaca; }
  }
  * { box-sizing: border-box; }
  body { margin: 0; font: 16px/1.55 ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; color: var(--ink); background: radial-gradient(1200px 600px at 10% -10%, #dbeafe 0%, transparent 55%), var(--bg); }
  main { max-width: 920px; margin: 0 auto; padding: 40px 20px 72px; }
  header.card { background: var(--card); border: 1px solid var(--line); border-radius: 16px; padding: 20px 22px; box-shadow: 0 10px 30px rgba(15,23,42,.06); }
  h1 { font-size: 1.75rem; margin: 6px 0 0; letter-spacing: -0.02em; }
  h2 { font-size: 1rem; margin: 28px 0 10px; text-transform: uppercase; letter-spacing: .08em; color: var(--muted); }
  .meta { color: var(--muted); font-size: 0.92rem; }
  .pill { display: inline-block; padding: 3px 10px; border-radius: 999px; font-size: 12px; background: var(--line); margin-right: 6px; }
  .pass { background: var(--pass); color: var(--pass-ink); }
  .fail { background: var(--fail); color: var(--fail-ink); }
  pre, .box { white-space: pre-wrap; word-break: break-word; background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 14px 16px; }
  ol { padding-left: 1.2em; }
  li { margin: 10px 0; }
  .tool { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 13px; }
  img.shot { max-width: 100%; border-radius: 12px; border: 1px solid var(--line); background: var(--card); }
  a { color: var(--accent); }
  figure { margin: 14px 0; }
</style>
</head>
<body>
<main>
<header class="card">
  <p class="meta">{{.Labels.Brand}}</p>
  <h1>{{.ID}}</h1>
  <p class="meta">
    <span class="pill">{{.Status}}</span>
    {{if .VerdictLabel}}<span class="pill {{.Verdict}}">{{.VerdictLabel}}</span>{{end}}
    {{if .Timing}}<br>{{.Timing}}{{end}}
  </p>
</header>
  <h2>{{.Labels.Task}}</h2>
  <div class="box">{{.Prompt}}</div>
  {{if .Summary}}<h2>{{.Labels.Summary}}</h2><div class="box">{{.Summary}}</div>{{end}}
  {{if .Extra}}<h2>{{.Labels.More}}</h2><div class="box">{{.Extra}}</div>{{end}}
  {{if .Skills}}<h2>{{.Labels.Skills}}</h2><ul>{{range .Skills}}<li class="tool">{{.}}</li>{{end}}</ul>{{end}}
  {{if .Steps}}<h2>{{.Labels.Timeline}}</h2><ol>{{range .Steps}}<li><span class="tool">{{.Tool}}</span> {{.Status}}{{if .Intent}} — {{.Intent}}{{end}}{{if .Output}}<pre>{{.Output}}</pre>{{end}}</li>{{end}}</ol>{{end}}
  {{$skills := skillSteps .Steps}}{{if $skills}}<h2>{{.Labels.SkillCalls}}</h2><ul>{{range $skills}}<li><span class="tool">{{.Tool}}</span> {{.Intent}} {{.Output}}</li>{{end}}</ul>{{end}}
  {{if .Shots}}<h2>{{.Labels.Screenshots}}</h2>{{range .Shots}}<figure><img class="shot" alt="screenshot" src="shots/{{.}}"><figcaption class="meta"><a href="shots/{{.}}">shots/{{.}}</a></figcaption></figure>{{end}}{{end}}
  {{if .Artifacts}}<h2>{{.Labels.Artifacts}}</h2><ul>{{range .Artifacts}}<li class="tool">{{.}}</li>{{end}}</ul>{{end}}
</main>
</body>
</html>
`))
