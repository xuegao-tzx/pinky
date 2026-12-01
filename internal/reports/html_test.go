package reports

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeHTML struct {
	html string
	err  error
}

func (f *fakeHTML) RenderHTML(context.Context, Input, []string) (string, error) {
	return f.html, f.err
}

func TestModelHTMLSanitizedAndServed(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.SetHTMLRenderer(&fakeHTML{html: `<!DOCTYPE html><html><head><meta charset="utf-8"><style>body{font:16px sans-serif}</style></head><body><h1>Custom</h1><script>alert(1)</script><img onerror="x" src="shots/1.png"></body></html>`})
	shot := filepath.Join(t.TempDir(), "screen.png")
	if err := os.WriteFile(shot, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	link, err := st.Write("http://127.0.0.1:7465", Input{
		ID: "cr-1", Prompt: "Review", Status: "done", Summary: "verdict: pass\nok",
		Kind: KindCodeCR, Shots: []string{shot},
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(link.Dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(page)
	if !strings.Contains(body, "Custom") || strings.Contains(strings.ToLower(body), "<script") || strings.Contains(body, `onerror`) {
		t.Fatalf("sanitized page:\n%s", body)
	}
}

func TestModelHTMLFallsBack(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.SetHTMLRenderer(&fakeHTML{err: errBoom})
	link, err := st.Write("http://127.0.0.1:7465", Input{
		ID: "sess-2", Prompt: "Open app", Status: "done", Summary: "verdict: pass",
		Kind: KindSession, Locale: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(link.Dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(page)
	if !strings.Contains(body, "Open app") || !strings.Contains(body, "Summary") {
		t.Fatalf("template fallback:\n%s", body)
	}
}

var errBoom = errString("boom")

type errString string

func (e errString) Error() string { return string(e) }

func TestModelHTMLEmptyUsesTemplate(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.SetHTMLRenderer(&fakeHTML{html: "just text, not html"})
	link, err := st.Write("http://127.0.0.1:7465", Input{ID: "x", Prompt: "P", Status: "done", Summary: "ok"})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(link.Dir, "index.html"))
	if !strings.Contains(string(page), "<h2>Summary</h2>") {
		t.Fatalf("%s", page)
	}
}

func TestSanitizeHTML(t *testing.T) {
	in := `<!DOCTYPE html><html><body><p>Hi</p><script>bad()</script><a href="javascript:alert(1)">x</a></body></html>`
	out := SanitizeHTML(in)
	if strings.Contains(out, "script") || strings.Contains(out, "javascript:") {
		t.Fatalf("%s", out)
	}
}

func TestModelHTMLStripsFenceAndPreface(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw := "Here is the page:\n\n```html\n<!DOCTYPE html><html><head><meta charset=\"utf-8\"><style>body{font:16px sans-serif}</style></head><body><h1>OK</h1></body></html>\n```\nDone."
	st.SetHTMLRenderer(&fakeHTML{html: raw})
	link, err := st.Write("http://127.0.0.1:7465", Input{ID: "fence", Prompt: "p", Status: "done", Summary: "ok", Kind: KindCodeCR})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(link.Dir, "index.html"))
	body := string(page)
	if strings.Contains(body, "```") || strings.Contains(body, "Here is") || strings.Contains(body, "Done") {
		t.Fatalf("%s", body)
	}
	if !strings.Contains(body, "<h1>OK</h1>") {
		t.Fatalf("%s", body)
	}
}

func TestSessionReportUsesRenderer(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.SetHTMLRenderer(&fakeHTML{html: `<!DOCTYPE html><html><head><meta charset="utf-8"></head><body><p>Session page</p></body></html>`})
	link, err := st.Write("http://127.0.0.1:7465", Input{ID: "task-session", Prompt: "Ride", Status: "done", Summary: "done", Kind: KindSession})
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(link.Dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "Session page") {
		t.Fatalf("%s", page)
	}
}