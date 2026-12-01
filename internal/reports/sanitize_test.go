package reports

import (
	"strings"
	"testing"
)

func TestUnwrapModelHTMLStripsPrefaceAndFence(t *testing.T) {
	in := "Sure! Here is the report.\n\n```html\n<!DOCTYPE html><html><head><meta charset=\"utf-8\"></head><body><p>Hi</p></body></html>\n```\n"
	out := UnwrapModelHTML(in)
	if strings.Contains(out, "```") || strings.Contains(out, "Sure!") {
		t.Fatalf("unwrap left noise:\n%s", out)
	}
	if !strings.HasPrefix(strings.ToLower(out), "<!doctype") {
		t.Fatalf("bad start: %q", out)
	}
}

func TestPrepareModelHTMLTrailingFence(t *testing.T) {
	in := "```html\n<!DOCTYPE html><html><body><p>x</p></body></html>\n```\nThanks!"
	out := PrepareModelHTML(in)
	if strings.Contains(out, "Thanks") || strings.Contains(out, "```") {
		t.Fatalf("%q", out)
	}
}

func TestPublicReportURLStripsToken(t *testing.T) {
	got := PublicReportURL("http://127.0.0.1:7465/reports/mr-1-cr/?t=abcdef")
	want := "http://127.0.0.1:7465/reports/mr-1-cr/"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFixHiddenLangPanelsShowsWrappedPanel(t *testing.T) {
	in := `<!DOCTYPE html><html><head><style>.panel{display:none}#lang-zh:checked ~ .panels #panel-zh{display:block}</style></head><body>
<input id="lang-zh" type="radio" checked><div class="wrap"><div class="panels"><section class="panel" id="panel-zh">可见</section></div></div></body></html>`
	out := FixHiddenLangPanels(in)
	if !strings.Contains(out, "pinky-lang-fix") || !strings.Contains(out, "#lang-zh:checked ~ * #panel-zh") {
		t.Fatalf("%s", out)
	}
	if FixHiddenLangPanels(out) != out {
		t.Fatal("not idempotent")
	}
}

func TestRebaseReportURL(t *testing.T) {
	got := RebaseReportURL("http://127.0.0.1:7465", "http://172.20.42.73:7465/reports/mr-9-cr/?t=abc")
	want := "http://127.0.0.1:7465/reports/mr-9-cr/?t=abc"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	got = RebaseReportURL("http://127.0.0.1:7465", "http://172.20.42.73:7465/reports/mr-9-cr/")
	want = "http://127.0.0.1:7465/reports/mr-9-cr/"
	if got != want {
		t.Fatalf("public got %q want %q", got, want)
	}
}