package gitlabhook

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
)

// AutoTestTarget is which automated test path to run for a merge request.
type AutoTestTarget string

const (
	AutoTestTargetApp         AutoTestTarget = "app"
	AutoTestTargetBackendWeb  AutoTestTarget = "backend_web"
)

// TextComplete calls Ask Pinky once (system + user prompt).
type TextComplete func(ctx context.Context, system, user string) (string, error)

// ClassifyAutoTest picks PC backend web tests (pc-auto-test) vs phone app tests.
func ClassifyAutoTest(ctx context.Context, workDir string, proj Project, ev Event, snap Snapshot, complete TextComplete) (AutoTestTarget, string, error) {
	if complete != nil {
		if target, reason, ok := classifyWithModel(ctx, workDir, proj, ev, snap, complete); ok {
			return target, reason, nil
		}
	}
	target, reason := classifyHeuristic(workDir, snap)
	return target, reason, nil
}

func classifyWithModel(ctx context.Context, workDir string, proj Project, ev Event, snap Snapshot, complete TextComplete) (AutoTestTarget, string, bool) {
	sys := `You classify merge requests for automated testing. Reply with JSON only: {"target":"backend_web"|"app","reason":"one short sentence in 简体中文"}.
- backend_web: 公司后台/管理端/运营端 Web 前端（PC 浏览器、SSO 登录、后台列表表单类页面）；应使用 pc-auto-test（playwright）而不是手机 App 测试。
- app: 移动端 App、小程序、骑行用车等需要在真实手机上跑 flows 的改动。
When unsure, prefer app.`
	var b strings.Builder
	b.WriteString("Merge request context:\n")
	fmtProject(&b, proj, ev, snap)
	if hints := changedFileHints(workDir, 80); hints != "" {
		b.WriteString("\nChanged paths (sample):\n")
		b.WriteString(hints)
	}
	text, err := complete(ctx, sys, b.String())
	if err != nil || strings.TrimSpace(text) == "" {
		return "", "", false
	}
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	var out struct {
		Target string `json:"target"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return "", "", false
	}
	switch strings.ToLower(strings.TrimSpace(out.Target)) {
	case "backend_web", "backend-web", "backend", "web", "pc", "admin":
		return AutoTestTargetBackendWeb, strings.TrimSpace(out.Reason), true
	case "app", "mobile", "phone":
		return AutoTestTargetApp, strings.TrimSpace(out.Reason), true
	default:
		return "", "", false
	}
}

func fmtProject(b *strings.Builder, proj Project, ev Event, snap Snapshot) {
	b.WriteString("Project: ")
	b.WriteString(proj.Project)
	b.WriteString("\nTitle: ")
	b.WriteString(snap.Title)
	b.WriteString("\nDescription:\n")
	b.WriteString(snap.Description)
	b.WriteString("\nURL: ")
	b.WriteString(snap.URL)
	b.WriteString("\nMR !")
	b.WriteString(itoa(ev.IID))
	b.WriteByte('\n')
}

func classifyHeuristic(workDir string, snap Snapshot) (AutoTestTarget, string) {
	text := strings.ToLower(snap.Title + "\n" + snap.Description)
	webScore, appScore := 0, 0
	webKeys := []string{"后台", "管理端", "运营端", "pc端", "pc端", "playwright", "hbmar", "bos", "admin", "portal", "pc-auto"}
	appKeys := []string{"app", "android", "ios", "小程序", "flutter", "骑行", "用车", "h5-ai", "riding", "unlock", "iphone", "安卓"}
	for _, k := range webKeys {
		if strings.Contains(text, k) {
			webScore += 2
		}
	}
	for _, k := range appKeys {
		if strings.Contains(text, k) {
			appScore += 2
		}
	}
	for _, p := range changedFilePaths(workDir, 120) {
		lp := strings.ToLower(p)
		switch {
		case strings.Contains(lp, "admin"), strings.Contains(lp, "backend"), strings.Contains(lp, "portal"),
			strings.Contains(lp, "dashboard"), strings.Contains(lp, "hbmar"), strings.Contains(lp, "/pc/"),
			strings.HasSuffix(lp, ".vue"), strings.HasSuffix(lp, ".tsx"), strings.Contains(lp, "playwright"):
			webScore++
		case strings.Contains(lp, "android"), strings.Contains(lp, "ios"), strings.Contains(lp, "flutter"),
			strings.Contains(lp, "miniapp"), strings.Contains(lp, "小程序"), strings.Contains(lp, "riding"):
			appScore++
		}
	}
	if webScore > appScore && webScore >= 2 {
		return AutoTestTargetBackendWeb, "启发式判断：更像后台 Web 前端改动。"
	}
	if appScore > 0 {
		return AutoTestTargetApp, "启发式判断：更像移动端 App 改动。"
	}
	return AutoTestTargetApp, "启发式判断：默认走手机 App 自动化测试。"
}

func changedFileHints(workDir string, max int) string {
	paths := changedFilePaths(workDir, max)
	if len(paths) == 0 {
		return ""
	}
	return strings.Join(paths, "\n")
}

func changedFilePaths(workDir string, max int) []string {
	if strings.TrimSpace(workDir) == "" {
		return nil
	}
	out, err := exec.Command("git", "-C", workDir, "diff", "--name-only", "HEAD").Output()
	if err != nil || len(out) == 0 {
		out, _ = exec.Command("git", "-C", workDir, "show", "--name-only", "--pretty=", "HEAD").Output()
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var paths []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		paths = append(paths, filepath.ToSlash(line))
		if max > 0 && len(paths) >= max {
			break
		}
	}
	return paths
}