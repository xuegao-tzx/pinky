package reports

import (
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
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = strings.TrimSpace(s[i+1:])
		}
		if j := strings.LastIndex(s, "```"); j >= 0 {
			s = strings.TrimSpace(s[:j])
		}
	}
	return strings.TrimSpace(s)
}