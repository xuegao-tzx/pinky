package gitlabhook

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/approutes"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/reports"
	"github.com/DIYgod/pinky/internal/skills"
)

// Runner turns a merge request into code review and automated tests,
// an HTML report, and a comment on the merge request.
type Runner struct {
	Tasks    mcp.Tasks
	Skills   *skills.Library
	Routes   *approutes.Catalog
	Reports  *reports.Store
	Projects *Projects
	// Phone is the device id to run on. Empty means no phone is connected.
	Phone func() string
	// Origin is the report link GitLab can open, such as http://10.0.0.8:7465.
	Origin func() string
	Log    *slog.Logger
}

// Handle runs after the webhook has already answered 200.
func (r *Runner) Handle(ctx context.Context, proj Project, ev Event) {
	if r == nil {
		return
	}
	log := r.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	client := &Client{Base: proj.BaseURL, Project: proj.Project, Token: proj.Token}
	snap, err := client.Load(ctx, ev.IID, ev)
	if err != nil {
		log.Warn("gitlab merge request", "project", proj.Project, "mr", ev.IID, "err", err.Error())
	}
	var parts []string
	var steps []reports.Step
	var shots []string
	if proj.CodeReview {
		sum, st, sh := r.one(ctx, proj, ev, snap, true)
		parts = append(parts, "代码 CR\n"+sum)
		steps = append(steps, st...)
		shots = append(shots, sh...)
	}
	if proj.AutoTest {
		sum, st, sh := r.one(ctx, proj, ev, snap, false)
		parts = append(parts, "自动化测试\n"+sum)
		steps = append(steps, st...)
		shots = append(shots, sh...)
	}
	if len(parts) == 0 {
		parts = append(parts, "这个项目没有打开代码 CR，也没有打开自动化测试。")
	}
	summary := strings.Join(parts, "\n\n")
	reportURL := ""
	if r.Reports != nil {
		id := fmt.Sprintf("mr-%d-%s", ev.IID, short(ev.SHA))
		if ev.SHA == "" {
			id = fmt.Sprintf("mr-%s-%d", proj.ID, ev.IID)
		}
		base := "http://127.0.0.1:7465"
		if r.Origin != nil {
			if o := strings.TrimRight(strings.TrimSpace(r.Origin()), "/"); o != "" {
				base = o
			}
		}
		link, err := r.Reports.Write(base, reports.Input{
			ID: id, Prompt: snap.Title + "\n" + snap.Description, Status: "done",
			Summary: summary, Steps: steps, Shots: shots,
		})
		if err != nil {
			log.Warn("report", "mr", ev.IID, "err", err.Error())
		} else {
			reportURL = link.URL
		}
	}
	note := comment(summary, reportURL)
	note = strings.ReplaceAll(note, proj.Token, "[redacted]")
	note = strings.ReplaceAll(note, proj.Secret, "[redacted]")
	if proj.Token != "" {
		if err := client.PostNote(ctx, ev.IID, note); err != nil {
			log.Warn("gitlab note", "project", proj.Project, "mr", ev.IID, "err", err.Error())
			summary += "\n\n评论没有发出：" + err.Error()
		}
	}
	if r.Projects != nil {
		r.Projects.AddRun(Run{
			ID: newID(), ProjectID: proj.ID, MRIID: ev.IID, At: time.Now().UTC(),
			Status: "done", Summary: trim(summary, 2000), ReportURL: reportURL,
		})
	}
}

func (r *Runner) one(ctx context.Context, proj Project, ev Event, snap Snapshot, review bool) (string, []reports.Step, []string) {
	if r.Tasks == nil {
		return "没有接到应用内的模型。", nil, nil
	}
	phone := ""
	if r.Phone != nil {
		phone = r.Phone()
	}
	if phone == "" {
		return "没有连接的手机，这次没有跑模型。", nil, nil
	}
	var ids []string
	if review && r.Skills != nil {
		for _, s := range r.Skills.CodeReviewRun() {
			ids = append(ids, s.ID)
		}
		if len(ids) == 0 {
			return "没有启用并标记为代码 CR 的技能。", nil, nil
		}
	}
	brief := ""
	if r.Skills != nil {
		if review {
			brief = r.Skills.Brief(ids)
		} else {
			brief = r.Skills.Prompt()
		}
	}
	task := promptFor(proj, ev, snap, review, r.Routes)
	agent := gateway.AgentInfo{Name: "OhoPinky", Client: "ohopinky-cr"}
	started, err := r.Tasks.Run(mcp.TaskRequest{Agent: agent, Device: phone, Task: task, SkillText: brief})
	if err != nil {
		return err.Error(), nil, nil
	}
	done := waitDone(ctx, r.Tasks, agent.Name, started)
	var steps []reports.Step
	var shots []string
	for _, st := range done.Log {
		steps = append(steps, reports.Step{At: st.At, Tool: st.Tool, Intent: st.Intent, Status: st.Status, Output: st.Output, Skill: strings.HasPrefix(st.Tool, "skill_")})
		for _, line := range strings.Split(st.Output, "\n") {
			if path, ok := strings.CutPrefix(strings.TrimSpace(line), "screenshot: "); ok && path != "" {
				shots = append(shots, path)
			}
		}
	}
	sum := strings.TrimSpace(done.Summary)
	if sum == "" {
		sum = done.End
	}
	if v := reports.Verdict(sum); v != "" && !strings.Contains(strings.ToLower(sum), "verdict:") {
		sum = "verdict: " + v + "\n" + sum
	}
	return sum, steps, shots
}

func waitDone(ctx context.Context, tasks mcp.Tasks, agent string, t mcp.Task) mcp.Task {
	for t.Running() {
		next, err := tasks.Wait(ctx, agent, t.ID, t.Version)
		if err != nil {
			return t
		}
		t = next
	}
	return t
}

func promptFor(proj Project, ev Event, snap Snapshot, review bool, routes *approutes.Catalog) string {
	var b strings.Builder
	if review {
		b.WriteString("Review this merge request with the code-review skills listed below. Call the orchestrator skills. Do not skill_run an atomic cr-* helper yourself when an orchestrator is listed; those skills call the helpers. End the summary with a line `verdict: pass` or `verdict: fail`.\n\n")
	} else {
		b.WriteString("Run the automated test flow for this merge request. Use the skill test-case-rag-plan to turn the requirements below into cases, then execute the cases on the app. Other imported skills apply when they fit. Every required flow must pass. End the summary with `verdict: pass` or `verdict: fail`, and one line per required flow: `flow: <words>: pass` or `flow: <words>: fail`.\n\n")
		if proj.AppID != "" {
			fmt.Fprintf(&b, "App id: %s\n", proj.AppID)
			if routes != nil {
				for _, a := range routes.List() {
					if strings.EqualFold(a.Name, proj.AppID) || a.AndroidPackage == proj.AppID {
						fmt.Fprintf(&b, "App name: %s\nPackage: %s\nScheme: %s\n", a.Name, a.AndroidPackage, a.Scheme)
					}
				}
			}
		}
		if flows := strings.TrimSpace(proj.RequiredFlows); flows != "" {
			b.WriteString("Required flows:\n")
			b.WriteString(flows)
			b.WriteString("\n\n")
		}
	}
	fmt.Fprintf(&b, "Project: %s\nMerge request !%d\nTitle: %s\nURL: %s\n\nDescription:\n%s\n", proj.Project, ev.IID, snap.Title, snap.URL, snap.Description)
	if snap.Issues != "" {
		b.WriteString("\nLinked issues:\n")
		b.WriteString(snap.Issues)
		b.WriteString("\n")
	}
	if snap.Commits != "" {
		b.WriteString("\nCommits:\n")
		b.WriteString(snap.Commits)
		b.WriteString("\n")
	}
	if review && snap.Diff != "" {
		b.WriteString("\nDiff:\n")
		b.WriteString(snap.Diff)
	}
	return b.String()
}

func comment(summary, reportURL string) string {
	var b strings.Builder
	b.WriteString("OhoPinky\n\n")
	b.WriteString(strings.TrimSpace(summary))
	if reportURL != "" {
		b.WriteString("\n\n报告: ")
		b.WriteString(reportURL)
		b.WriteString("\n\n如果这个链接在局域网里，上面的文字就是结果，不打开链接也能看。")
	}
	return b.String()
}
