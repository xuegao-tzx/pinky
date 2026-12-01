package gitlabhook

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/reports"
	"github.com/DIYgod/pinky/internal/skills"
)

type pathResult struct {
	section string
	summary string
	steps   []reports.Step
	shots   []string
	askNote string
	idTail  string
	kind    string
}

func (r *Runner) reportSettings() (base, locale string) {
	base = "http://127.0.0.1:7465"
	if r.Origin != nil {
		if o := strings.TrimRight(strings.TrimSpace(r.Origin()), "/"); o != "" {
			base = o
		}
	}
	locale = "zh-Hans"
	if r.Locale != nil {
		if l := strings.TrimSpace(r.Locale()); l != "" {
			locale = l
		}
	}
	return base, locale
}

func reportIDFor(ev Event, proj Project, tail string) string {
	id := fmt.Sprintf("mr-%d-%s", ev.IID, short(ev.SHA))
	if ev.SHA == "" {
		id = fmt.Sprintf("mr-%s-%d", proj.ID, ev.IID)
	}
	if tail != "" {
		id += "-" + tail
	}
	return id
}

type checkoutGate struct {
	once sync.Once
	dir  string
	err  error
	run  *Runner
	ctx  context.Context
	cli  *Client
	ev   Event
}

func (g *checkoutGate) dirOrErr() (string, error) {
	g.once.Do(func() {
		g.dir, g.err = g.run.prepareCheckout(g.ctx, g.cli, g.ev)
	})
	return g.dir, g.err
}

func (r *Runner) publishPath(ctx context.Context, client *Client, proj Project, ev Event, snap Snapshot, res pathResult, base, locale string, log *slog.Logger) {
	kind := res.kind
	if kind == "" {
		kind = reports.KindSession
	}
	summary := redactPublication(strings.TrimSpace(res.summary), proj.Token, proj.Secret)
	reportURL := ""
	if r.Reports != nil && summary != "" {
		link, err := r.Reports.Write(base, reports.Input{
			ID: reportIDFor(ev, proj, res.idTail), Prompt: snap.Title + "\n" + snap.Description,
			Status: "done", Summary: summary, Steps: res.steps, Shots: res.shots, Locale: locale,
			Kind: kind, Redact: []string{proj.Token, proj.Secret},
		})
		if err != nil {
			log.Warn("report", "mr", ev.IID, "path", res.idTail, "err", err.Error())
		} else {
			reportURL = link.PublicURL
		}
	}
	if proj.Token != "" && summary != "" {
		note := pathComment(res.section, summary, reportURL)
		if err := client.PostNote(ctx, ev.IID, note); err != nil {
			log.Warn("gitlab note", "project", proj.Project, "mr", ev.IID, "path", res.idTail, "err", err.Error())
		}
	}
	if r.Projects != nil && summary != "" {
		r.Projects.AddRun(Run{
			ID: newID(), ProjectID: proj.ID, MRIID: ev.IID, At: time.Now().UTC(),
			Status: "done", Summary: trim(res.section+"\n"+summary, 2000), ReportURL: reportURL,
		})
	}
	if res.askNote != "" && proj.Token != "" {
		ask := "OhoPinky 代码 CR 需要你的确认：\n\n" + res.askNote
		if err := client.PostNote(ctx, ev.IID, ask); err != nil {
			log.Warn("gitlab ask note", "project", proj.Project, "mr", ev.IID, "err", err.Error())
		}
	}
}

func pathComment(section, summary, reportURL string) string {
	var b strings.Builder
	b.WriteString("### OhoPinky\n\n")
	if s := strings.TrimSpace(section); s != "" {
		b.WriteString("**")
		b.WriteString(s)
		b.WriteString("**\n\n")
	}
	b.WriteString(strings.TrimSpace(summary))
	if reportURL != "" {
		reportURL = reports.PublicReportURL(reportURL)
		b.WriteString("\n\n---\n\n**报告** · ")
		b.WriteString(reportURL)
		b.WriteString("\n\n如果这个链接在局域网里，上面的文字就是结果，不打开链接也能看。")
	}
	return b.String()
}

func autoTestRagPlanProblem(lib *skills.Library) string {
	if lib == nil {
		return "未加载 Skill 库，无法运行 test-case-rag-plan 生成用例。"
	}
	var found, enabled bool
	for _, s := range lib.List() {
		if s.ID == "test-case-rag-plan" {
			found = true
			enabled = s.Enabled
			break
		}
	}
	if !found {
		return "未导入 test-case-rag-plan，无法从本次合并请求的源码生成测试用例。请在设置里导入该 Skill 后重试。"
	}
	if !enabled {
		return "test-case-rag-plan 未启用，无法从本次合并请求的源码生成测试用例。请先在设置里启用该 Skill。"
	}
	return ""
}