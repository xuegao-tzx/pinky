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