package reports

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	scriptBlockRE   = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>`)
	scriptTagRE     = regexp.MustCompile(`(?is)<script\b[^>]*>`)
	eventAttrRE     = regexp.MustCompile(`(?is)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	jsURLRE         = regexp.MustCompile(`(?i)(href|src)\s*=\s*["']?\s*javascript:`)
	urlWithUserinfo = regexp.MustCompile(`(?i)(https?://)[^/\s'"]+@`)
)

// SanitizeHTML removes active content from a model-generated report page.
func SanitizeHTML(html string) string {
	html = strings.TrimSpace(html)
	if html == "" {
		return ""
	}
	html = scriptBlockRE.ReplaceAllString(html, "")
	html = scriptTagRE.ReplaceAllString(html, "")
	html = eventAttrRE.ReplaceAllString(html, "")
	html = jsURLRE.ReplaceAllString(html, `$1="#"`)
	html = urlWithUserinfo.ReplaceAllString(html, "$1")
	return strings.TrimSpace(html)
}

// LooksLikeHTML reports whether s is plausibly a full HTML document.
func LooksLikeHTML(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return false
	}
	return strings.HasPrefix(s, "<!doctype") || strings.Contains(s, "<html")
}

// HTMLUseful is true when sanitized HTML is worth serving instead of the template.
func HTMLUseful(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) >= 80 && (strings.HasPrefix(strings.ToLower(s), "<!doctype") || strings.Contains(strings.ToLower(s), "<html"))
}

// RedactLiterals replaces secrets in stored report text.
func RedactLiterals(text string, secrets []string) string {
	for _, sec := range secrets {
		sec = strings.TrimSpace(sec)
		if sec != "" {
			text = strings.ReplaceAll(text, sec, "[redacted]")
		}
	}
	return urlWithUserinfo.ReplaceAllString(text, "$1")
}

// UnwrapModelHTML extracts HTML from a fenced or quoted model reply.
func UnwrapModelHTML(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "```"); i > 0 {
		s = strings.TrimSpace(s[i:])
	}
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = strings.TrimSpace(s[i+1:])
		}
		if j := strings.LastIndex(s, "```"); j >= 0 {
			s = strings.TrimSpace(s[:j])
		}
	}
	return trimHTMLDocument(s)
}

// PrepareModelHTML unwraps model output and drops prose after the document.
func PrepareModelHTML(s string) string {
	return trimHTMLDocument(UnwrapModelHTML(s))
}

func trimHTMLDocument(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if i := strings.Index(lower, "<!doctype"); i > 0 {
		s = strings.TrimSpace(s[i:])
		lower = strings.ToLower(s)
	}
	if i := strings.Index(lower, "<html"); i > 0 && !strings.HasPrefix(lower, "<!doctype") {
		s = strings.TrimSpace(s[i:])
		lower = strings.ToLower(s)
	}
	if i := strings.LastIndex(lower, "</html>"); i >= 0 {
		s = s[:i+len("</html>")]
	}
	return strings.TrimSpace(s)
}

// FixHiddenLangPanels makes a CSS-only language switcher visible when the
// radios and the panels are not siblings. Model HTML often hides every
// .panel and only reveals one with "#id:checked ~ .panels", which matches
// nothing once .panels sits inside a wrapper.
func FixHiddenLangPanels(html string) string {
	if strings.Contains(html, "pinky-lang-fix") {
		return html
	}
	lower := strings.ToLower(html)
	if !strings.Contains(lower, "panel-zh") {
		return html
	}
	compact := strings.ReplaceAll(strings.ReplaceAll(lower, " ", ""), "\n", "")
	if !strings.Contains(compact, ".panel{display:none}") && !strings.Contains(compact, "display:none") {
		return html
	}
	const fix = `<style id="pinky-lang-fix">
#lang-zh:checked ~ * #panel-zh,
#lang-en:checked ~ * #panel-en,
#lang-ja:checked ~ * #panel-ja{display:block !important}
</style>`
	if i := strings.LastIndex(lower, "</head>"); i >= 0 {
		return html[:i] + fix + html[i:]
	}
	return fix + html
}

// PublicReportURL is safe to show in UI, comments, and logs (no ?t= token).
func PublicReportURL(full string) string {
	full = strings.TrimSpace(full)
	if full == "" {
		return ""
	}
	i := strings.Index(full, "?")
	if i < 0 {
		if !strings.HasSuffix(full, "/") && strings.Contains(full, "/reports/") {
			return full + "/"
		}
		return full
	}
	base := full[:i]
	if !strings.HasSuffix(base, "/") && strings.Contains(base, "/reports/") {
		base += "/"
	}
	return base
}

// RebaseReportURL keeps the report id (and ?t= when present) but uses base for the host.
func RebaseReportURL(base, raw string) string {
	id := ReportIDFromURL(raw)
	if id == "" {
		return PublicReportURL(raw)
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:7465"
	}
	u, err := url.Parse(raw)
	tok := ""
	if err == nil {
		tok = strings.TrimSpace(u.Query().Get("t"))
	}
	if tok != "" {
		return base + "/reports/" + id + "/?t=" + tok
	}
	return base + "/reports/" + id + "/"
}

// ReportIDFromURL reads the report id from a public or private report URL.
func ReportIDFromURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	path := raw
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		path = u.Path
	}
	id, _, ok := splitReport(path)
	if !ok {
		return ""
	}
	return id
}