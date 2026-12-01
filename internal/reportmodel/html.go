package reportmodel

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/pilot"
	"github.com/DIYgod/pinky/internal/reports"
)

// ModelHTML uses Ask Pinky's configured model for one-shot report HTML.
type ModelHTML struct {
	Config func() (pilot.Config, bool)
	Key    func(context.Context, string) (string, error)
	Locale func() string
	HTTP   *http.Client
	Log    *slog.Logger
}

func (m *ModelHTML) RenderHTML(ctx context.Context, in reports.Input, shotNames []string) (string, error) {
	if m == nil || m.Config == nil {
		return "", fmt.Errorf("reportmodel: no renderer")
	}
	cfg, on := m.Config()
	if !on {
		return "", fmt.Errorf("reportmodel: ask pinky off")
	}
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return "", fmt.Errorf("reportmodel: no model")
	}
	key := ""
	if m.Key != nil {
		k, err := m.Key(ctx, cfg.KeyName())
		if err != nil && !cfg.KeyOptional() {
			return "", err
		}
		key = k
	}
	locale := strings.TrimSpace(in.Locale)
	if locale == "" && m.Locale != nil {
		locale = strings.TrimSpace(m.Locale())
	}
	if locale == "" {
		locale = "en"
	}
	hc := m.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	text, _, err := pilot.CompleteText(ctx, cfg, key, hc, htmlSystemPrompt(locale), htmlUserPrompt(in, shotNames, locale))
	if err != nil {
		if m.log() != nil {
			m.log().Warn("report html model", "kind", in.Kind, "err", err)
		}
		return "", err
	}
	text = reports.PrepareModelHTML(text)
	text = reports.RedactLiterals(text, in.Redact)
	return text, nil
}

func (m *ModelHTML) log() *slog.Logger {
	if m != nil && m.Log != nil {
		return m.Log
	}
	return slog.Default()
}

func htmlSystemPrompt(locale string) string {
	lang := "English"
	switch strings.ToLower(locale) {
	case "zh-hans", "zh-cn", "zh":
		lang = "Simplified Chinese"
	case "ja", "ja-jp":
		lang = "Japanese"
	}
	return fmt.Sprintf(`You write self-contained HTML report pages for OhoPinky/Pinky task results.
The primary language is %s (headings, labels, status words). The page must also include full report content in English and Simplified Chinese (zh-Hans). When Japanese is listed below, include Japanese too.
Use a CSS-only language switcher at the top (styled <input type="radio"> with <label>, no JavaScript): one panel per language. Default the panel that matches the primary language.
The radio inputs and the panels must be siblings under the same parent, so a rule like "#lang-zh:checked ~ .panels #panel-zh {display:block}" actually matches. Do not wrap only the panels in an outer div while leaving the radios outside that div. The default language's text must be visible without a click.
Return one complete HTML document only: start with <!DOCTYPE html>, include <html>, <head> with <meta charset="utf-8"> and inline CSS in <style>, and <body>.
Use a polished, modern layout. Inline CSS is required; no external stylesheets.
Embed screenshots with <img src="shots/FILENAME"> using only the relative paths given.
Do not wrap the document in markdown code fences. Do not add prose before or after the HTML. Do not use <script>, javascript: URLs, or event-handler attributes.`, lang)
}

func htmlUserPrompt(in reports.Input, shotNames []string, locale string) string {
	var b strings.Builder
	b.WriteString("Required languages on the page: English, Simplified Chinese (zh-Hans), Japanese (ja) when Japanese panels are requested below.\n")
	fmt.Fprintf(&b, "Report kind: %s\n", kindLabel(in.Kind, locale))
	fmt.Fprintf(&b, "Report id: %s\n", in.ID)
	if t := strings.TrimSpace(in.Prompt); t != "" {
		fmt.Fprintf(&b, "\nTitle / task:\n%s\n", t)
	}
	if st := strings.TrimSpace(in.Status); st != "" {
		fmt.Fprintf(&b, "Status: %s\n", st)
	}
	v := strings.TrimSpace(in.Verdict)
	if v == "" {
		v = reports.Verdict(in.Summary)
	}
	if v != "" {
		fmt.Fprintf(&b, "Verdict: %s\n", v)
	}
	if in.Started.After(time.Time{}) || in.Ended.After(time.Time{}) {
		fmt.Fprintf(&b, "Started: %s\nEnded: %s\n", in.Started.Format(time.RFC3339), in.Ended.Format(time.RFC3339))
	}
	if in.Elapsed > 0 {
		fmt.Fprintf(&b, "Elapsed: %s\n", in.Elapsed.Round(time.Millisecond))
	}
	if s := strings.TrimSpace(in.Summary); s != "" {
		fmt.Fprintf(&b, "\nSummary:\n%s\n", s)
	}
	if e := strings.TrimSpace(in.Extra); e != "" {
		fmt.Fprintf(&b, "\nAdditional notes:\n%s\n", e)
	}
	if len(in.Skills) > 0 {
		b.WriteString("\nSkills:\n")
		for _, sk := range in.Skills {
			fmt.Fprintf(&b, "- %s\n", sk)
		}
	}
	if len(in.Steps) > 0 {
		b.WriteString("\nStep log (tool / intent / status / output excerpt):\n")
		for i, st := range in.Steps {
			fmt.Fprintf(&b, "%d. [%s] %s · %s", i+1, st.At.Format(time.RFC3339), st.Tool, st.Status)
			if st.Intent != "" {
				fmt.Fprintf(&b, " · %s", st.Intent)
			}
			b.WriteString("\n")
			if out := excerpt(st.Output, 400); out != "" {
				fmt.Fprintf(&b, "   %s\n", out)
			}
		}
	}
	if len(shotNames) > 0 {
		b.WriteString("\nScreenshot files (use these exact relative paths in img src):\n")
		for _, name := range shotNames {
			fmt.Fprintf(&b, "- shots/%s\n", name)
		}
	}
	if len(in.Artifacts) > 0 {
		b.WriteString("\nArtifacts:\n")
		for _, a := range in.Artifacts {
			fmt.Fprintf(&b, "- %s\n", a)
		}
	}
	return b.String()
}

func kindLabel(kind, locale string) string {
	switch strings.TrimSpace(kind) {
	case reports.KindCodeCR:
		switch strings.ToLower(locale) {
		case "zh-hans", "zh-cn", "zh":
			return "代码 CR"
		case "ja", "ja-jp":
			return "コードレビュー"
		default:
			return "Code review"
		}
	case reports.KindAutoTest:
		switch strings.ToLower(locale) {
		case "zh-hans", "zh-cn", "zh":
			return "自动化测试"
		case "ja", "ja-jp":
			return "自動テスト"
		default:
			return "Automated test"
		}
	default:
		switch strings.ToLower(locale) {
		case "zh-hans", "zh-cn", "zh":
			return "会话"
		case "ja", "ja-jp":
			return "セッション"
		default:
			return "Session"
		}
	}
}

func excerpt(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if max > 0 && len(s) > max {
		return s[:max] + "…"
	}
	return s
}