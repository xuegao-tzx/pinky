package gitlabhook

import (
	"net/url"
	"regexp"
	"strings"
)

var urlWithUserinfo = regexp.MustCompile(`(?i)(https?://)[^/\s'"]+@`)

// redactPublication removes secrets from text stored in reports or notes.
func redactPublication(text, token, secret string) string {
	if token != "" {
		text = strings.ReplaceAll(text, token, "[redacted]")
	}
	if secret != "" {
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}
	return scrubCredentialedURLs(text)
}

func scrubCredentialedURLs(text string) string {
	return urlWithUserinfo.ReplaceAllString(text, "$1")
}

func stripURLCredentials(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	parsed, err := url.Parse(s)
	if err != nil || parsed.User == nil {
		return s
	}
	parsed.User = nil
	return parsed.String()
}

func sanitizeGitArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = stripURLCredentials(a)
	}
	return strings.Join(out, " ")
}

func sanitizeGitOutput(text, token string) string {
	text = scrubCredentialedURLs(text)
	if token != "" {
		text = strings.ReplaceAll(text, token, "[redacted]")
	}
	// git sometimes echoes the remote URL from a credentialed clone.
	text = strings.ReplaceAll(text, "oauth2:"+token+"@", "oauth2:[redacted]@")
	return text
}