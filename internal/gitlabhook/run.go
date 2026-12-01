package gitlabhook

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// Complete calls Ask Pinky once to classify merge requests (optional).
	Complete TextComplete
	// Phone is a connected phone for code review when the project names
	// none. Empty means no phone is connected.
	Phone func() string
	// Phones lists phones Pinky knows, including ones that are offline.
	Phones func() []Handset
	// Origin is the report link GitLab can open, such as http://10.0.0.8:7465.
	Origin func() string
	// WorkRoot holds cloned merge request trees. Nil uses os.TempDir.
	WorkRoot func() string
	// Checkout clones the MR source. Nil uses Checkout.
	Checkout func(ctx context.Context, client *Client, ev Event, dir string) error
	// Locale is the report page language, such as zh-Hans.
	Locale func() string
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
	if !proj.CodeReview && !proj.AutoTest {
		res := pathResult{section: "Automation CR", summary: "这个项目没有打开代码 CR，也没有打开自动化测试。", idTail: "idle"}
		base, locale := r.reportSettings()
		r.publishPath(ctx, client, proj, ev, snap, res, base, locale, log)
		return
	}
	base, locale := r.reportSettings()
	gate := &checkoutGate{run: r, ctx: ctx, cli: client, ev: ev}
	defer func() {
		if gate.dir != "" {
			_ = os.RemoveAll(gate.dir)
		}
	}()
	var wg sync.WaitGroup
	if proj.CodeReview {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sum, st, sh, ask := r.oneReview(ctx, proj, ev, snap, gate.dirOrErr)
			r.publishPath(ctx, client, proj, ev, snap, pathResult{
				section: "代码 CR", summary: sum, steps: st, shots: sh, askNote: ask, idTail: "cr",
				kind: reports.KindCodeCR,
			}, base, locale, log)
		}()
	}
	if proj.AutoTest {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.publishPath(ctx, client, proj, ev, snap, r.runAutoTestPath(ctx, proj, ev, snap, gate), base, locale, log)
		}()
	}
	wg.Wait()
}

func (r *Runner) runAutoTestPath(ctx context.Context, proj Project, ev Event, snap Snapshot, gate *checkoutGate) pathResult {
	res := pathResult{section: "自动化测试", idTail: "autotest", kind: reports.KindAutoTest}
	workDir, err := gate.dirOrErr()
	if err != nil {
		res.summary = "检出合并请求源码失败：" + redactPublication(err.Error(), proj.Token, proj.Secret)
		return res
	}
	target, why, _ := ClassifyAutoTest(ctx, workDir, proj, ev, snap, r.Complete)
	if r.Log != nil {
		r.Log.Info("automation cr autotest route", "project", proj.Project, "mr", ev.IID, "target", target, "reason", why)
	}
	if target == AutoTestTargetBackendWeb {
		return r.runDeskAutoTest(ctx, proj, ev, snap, workDir, why)
	}
	if appsProblem := autoTestAppsProblem(proj); appsProblem != "" {
		if r.Log != nil {
			r.Log.Warn("automation cr apps", "project", proj.Project, "mr", ev.IID, "err", appsProblem)
		}
		res.summary = appsProblem
		return res
	}
	phones, problem := r.testPhones(proj)
	if problem != "" {
		if r.Log != nil {
			r.Log.Warn("automation cr phones", "project", proj.Project, "mr", ev.IID, "err", problem)
		}
		res.summary = problem
		return res
	}
	ragWarn := autoTestRagPlanProblem(r.Skills)
	var sums []string
	var steps []reports.Step
	var shots []string
	if why != "" {
		sums = append(sums, "路由：手机 App 自动化测试（"+why+"）")
	}
	for _, id := range phones {
		sum, st, sh := r.oneOn(ctx, proj, ev, snap, id, workDir, ragWarn)
		sums = append(sums, formatAutoTestSummary(id, sum))
		steps = append(steps, st...)
		shots = append(shots, sh...)
	}
	res.summary = strings.Join(sums, "\n\n")
	res.steps = steps
	res.shots = shots
	return res
}

func (r *Runner) runDeskAutoTest(ctx context.Context, proj Project, ev Event, snap Snapshot, workDir, routeNote string) pathResult {
	res := pathResult{section: "自动化测试（后台 Web）", idTail: "autotest-web", kind: reports.KindAutoTest}
	if prob := autoTestPcSkillProblem(r.Skills); prob != "" {
		res.summary = prob
		return res
	}
	if r.Tasks == nil {
		res.summary = "没有接到应用内的模型。"
		return res
	}
	var skillIDs []string
	var brief string
	if r.Skills != nil {
		skillIDs = r.Skills.AutomationSkillIDsDeskAutoTest()
		brief = r.Skills.AutomationBriefDeskAutoTest()
	}
	task := promptForDeskAutoTest(proj, ev, snap, skillIDs, workDir, routeNote)
	agent := gateway.AgentInfo{Name: "OhoPinky", Client: "ohopinky-cr"}
	started, err := r.Tasks.Run(mcp.TaskRequest{
		Agent: agent, Device: "desk-autotest", DeskAutoTest: true,
		Task: task, SkillText: brief,
	})
	if err != nil {
		res.summary = err.Error()
		return res
	}
	done := waitDone(ctx, r.Tasks, agent.Name, started)
	res.steps, res.shots = stepsFromTask(done)
	sum := summarizeTaskResult(done)
	if routeNote != "" {
		sum = "路由：后台 Web（pc-auto-test）— " + routeNote + "\n\n" + sum
	}
	if v := reports.Verdict(sum); v != "" && !strings.Contains(strings.ToLower(sum), "verdict:") && done.End != "stopped" && done.End != "cancelled" {
		sum = "verdict: " + v + "\n" + sum
	}
	res.summary = sum
	return res
}

// Handset is a phone the Automation CR page can assign to a project.
type Handset struct {
	ID, Name string
	Online   bool
}

// testPhones are the selected phones that are online. A problem is a
// sentence for the merge request comment: no phone was chosen, or every
// chosen phone is offline. It does not pick some other phone.
func (r *Runner) testPhones(proj Project) (online []string, problem string) {
	if len(proj.Devices) == 0 {
		return nil, "这个项目没有选择跑自动化测试的手机。"
	}
	known := map[string]Handset{}
	if r.Phones != nil {
		for _, h := range r.Phones() {
			known[h.ID] = h
		}
	}
	var off []string
	for _, id := range proj.Devices {
		h, ok := known[id]
		if !ok || !h.Online {
			name := id
			if ok && h.Name != "" {
				name = h.Name
			}
			off = append(off, name)
			continue
		}
		online = append(online, h.ID)
	}
	if len(online) == 0 {
		return nil, "选择的手机都不在线：" + strings.Join(off, "、")
	}
	return online, ""
}

func (r *Runner) oneReview(ctx context.Context, proj Project, ev Event, snap Snapshot, checkout func() (string, error)) (summary string, steps []reports.Step, shots []string, askNote string) {
	if r.Tasks == nil {
		return "没有接到应用内的模型。", nil, nil, ""
	}
	var skillIDs []string
	if r.Skills != nil {
		skillIDs = r.Skills.AutomationSkillIDs(true)
	}
	if len(skillIDs) == 0 {
		return "没有可用的 CR 技能，请先在设置里导入并启用代码审查相关 Skill。", nil, nil, ""
	}
	workDir, err := checkout()
	if err != nil {
		return "检出合并请求源码失败：" + redactPublication(err.Error(), proj.Token, proj.Secret), nil, nil, ""
	}
	brief := ""
	if r.Skills != nil {
		brief = r.Skills.AutomationBrief(true)
	}
	task := promptForReview(proj, ev, snap, workDir, skillIDs)
	agent := gateway.AgentInfo{Name: "OhoPinky", Client: "ohopinky-cr"}
	started, err := r.Tasks.Run(mcp.TaskRequest{Agent: agent, Device: "desk-review", DeskReview: true, Task: task, SkillText: brief})
	if err != nil {
		return err.Error(), nil, nil, ""
	}
	done := waitDone(ctx, r.Tasks, agent.Name, started)
	steps, shots = stepsFromTask(done)
	sum := summarizeTaskResult(done)
	if q, ok := askUserText(sum); ok {
		askNote = q
	}
	if v := reports.Verdict(sum); v != "" && !strings.Contains(strings.ToLower(sum), "verdict:") && done.End != "stopped" && done.End != "cancelled" {
		sum = "verdict: " + v + "\n" + sum
	}
	return sum, steps, shots, askNote
}

func (r *Runner) prepareCheckout(ctx context.Context, client *Client, ev Event) (string, error) {
	root := os.TempDir()
	if r.WorkRoot != nil {
		if w := strings.TrimSpace(r.WorkRoot()); w != "" {
			root = w
		}
	}
	dir := filepath.Join(root, "mr-"+itoa(ev.IID)+"-"+short(ev.SHA))
	if r.Checkout != nil {
		if err := r.Checkout(ctx, client, ev, dir); err != nil {
			return "", err
		}
		return dir, nil
	}
	branch, sha, err := client.MergeSource(ctx, ev.IID)
	if err != nil {
		branch, sha = "", strings.TrimSpace(ev.SHA)
	}
	if sha == "" {
		sha = strings.TrimSpace(ev.SHA)
	}
	repo, err := client.RepoCloneURL(ctx)
	if err != nil {
		return "", err
	}
	if err := Checkout(ctx, repo, client.Token, branch, sha, dir); err != nil {
		return "", err
	}
	return dir, nil
}

func (r *Runner) oneOn(ctx context.Context, proj Project, ev Event, snap Snapshot, phone, workDir, ragWarn string) (string, []reports.Step, []string) {
	if r.Tasks == nil {
		return "没有接到应用内的模型。", nil, nil
	}
	if phone == "" {
		return "没有连接的手机，这次没有跑模型。", nil, nil
	}
	var brief string
	var skillIDs []string
	if r.Skills != nil {
		skillIDs = r.Skills.AutomationSkillIDs(false)
		brief = r.Skills.AutomationBrief(false)
	}
	task := promptForAutoTest(proj, ev, snap, skillIDs, r.Routes, workDir, ragWarn)
	agent := gateway.AgentInfo{Name: "OhoPinky", Client: "ohopinky-cr"}
	started, err := r.Tasks.Run(mcp.TaskRequest{Agent: agent, Device: phone, Task: task, Apps: launchIDs(proj, r.Routes), SkillText: brief})
	if err != nil {
		return err.Error(), nil, nil
	}
	done := waitDone(ctx, r.Tasks, agent.Name, started)
	steps, shots := stepsFromTask(done)
	sum := summarizeTaskResult(done)
	if ragWarn != "" && !strings.Contains(sum, ragWarn) {
		sum = ragWarn + "\n\n" + sum
	}
	if v := reports.Verdict(sum); v != "" && !strings.Contains(strings.ToLower(sum), "verdict:") && done.End != "stopped" && done.End != "cancelled" {
		sum = "verdict: " + v + "\n" + sum
	}
	return sum, steps, shots
}

func waitDone(ctx context.Context, tasks mcp.Tasks, agent string, t mcp.Task) mcp.Task {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	wait := func(version int) (mcp.Task, bool) {
		next, err := tasks.Wait(ctx, agent, t.ID, version)
		if err != nil {
			return next, true
		}
		return next, false
	}
	for t.Running() {
		select {
		case <-tick.C:
			if cur, ok := tasks.Task(agent, t.ID); ok && !cur.Running() {
				return cur
			}
		default:
		}
		next, stop := wait(t.Version)
		if stop {
			return next
		}
		t = next
	}
	return t
}

func autoTestAppsProblem(proj Project) string {
	if len(proj.Apps()) == 0 {
		return "未配置测试 App，请先在项目里从「设置 › 自动化 › App 路由」选择至少一个测试 App。"
	}
	return ""
}

func launchIDs(proj Project, routes *approutes.Catalog) []string {
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, pick := range proj.Apps() {
		if routes == nil {
			add(pick)
			continue
		}
		for _, a := range routes.List() {
			if !strings.EqualFold(a.Name, pick) && a.AndroidPackage != pick && a.IOSBundleID != pick {
				continue
			}
			add(a.AndroidPackage)
			add(a.IOSBundleID)
		}
	}
	return out
}

func stepsFromTask(done mcp.Task) (steps []reports.Step, shots []string) {
	for _, st := range done.Log {
		steps = append(steps, reports.Step{At: st.At, Tool: st.Tool, Intent: st.Intent, Status: st.Status, Output: st.Output, Skill: strings.HasPrefix(st.Tool, "skill_")})
		for _, line := range strings.Split(st.Output, "\n") {
			if path, ok := strings.CutPrefix(strings.TrimSpace(line), "screenshot: "); ok && path != "" {
				shots = append(shots, path)
			}
		}
	}
	return steps, shots
}

func askUserText(sum string) (string, bool) {
	sum = strings.TrimSpace(sum)
	const mark = "ask_user:"
	if i := strings.Index(strings.ToLower(sum), mark); i >= 0 {
		return strings.TrimSpace(sum[i+len(mark):]), true
	}
	return "", false
}

func formatAutoTestSummary(device, sum string) string {
	sum = strings.TrimSpace(sum)
	if sum == "" {
		sum = "（无模型输出）"
	}
	return device + ":\n" + sum
}

func summarizeTaskResult(done mcp.Task) string {
	sum := strings.TrimSpace(done.Summary)
	switch done.End {
	case "stopped":
		var parts []string
		parts = append(parts, "已停止（用户在 Pinky 里按了停止或取消了任务）。")
		if sum != "" && !strings.EqualFold(sum, "stopped") {
			parts = append(parts, sum)
		}
		if hint := partialFromLog(done); hint != "" {
			parts = append(parts, hint)
		}
		if line := usageLine(done); line != "" {
			parts = append(parts, line)
		}
		return strings.Join(parts, "\n")
	case "cancelled":
		var parts []string
		parts = append(parts, "任务已取消。")
		if sum != "" {
			parts = append(parts, sum)
		}
		if line := usageLine(done); line != "" {
			parts = append(parts, line)
		}
		return strings.Join(parts, "\n")
	}
	if sum == "" {
		sum = done.End
	}
	if line := usageLine(done); line != "" && !strings.Contains(sum, "token") {
		sum += "\n" + line
	}
	return sum
}

func partialFromLog(done mcp.Task) string {
	for i := len(done.Log) - 1; i >= 0; i-- {
		st := done.Log[i]
		if strings.HasPrefix(st.Tool, "skill_") {
			if out := strings.TrimSpace(st.Output); out != "" {
				return "已执行步骤: " + st.Tool + " — " + oneLine(out, 240)
			}
			return "已执行步骤: " + st.Tool
		}
	}
	return ""
}

func usageLine(done mcp.Task) string {
	if !done.UsageKnown {
		return ""
	}
	tokens := done.Tokens
	if tokens == 0 {
		tokens = done.InputTokens + done.OutputTokens
	}
	return fmt.Sprintf("Token 用量：输入 %d，输出 %d，合计 %d。", done.InputTokens, done.OutputTokens, tokens)
}

func oneLine(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if max > 0 && len(s) > max {
		return s[:max] + "…"
	}
	return s
}

const gitLabCommentFormatGuide = `Format the summary for a GitLab merge request comment in clear Markdown: use **Verdict** and **Summary** labels, short sections with ### headings, and bullet lists for findings. Keep facts accurate; do not use HTML or scripts in the comment.
`

const ridingTestDataRules = `When preparing riding test data (造数), use only the simulator or virtual bike flows from riding-tools and h5-ai-auto-test—never a real bike (真车).
If a bike is unavailable (including no response to 确认开锁), switch to a different simulator bike and retry up to 3 times after the first attempt (4 total), never reusing the same bike. If all fail, say why and end on the failure path.
`

func promptForReview(proj Project, ev Event, snap Snapshot, workDir string, skillIDs []string) string {
	var b strings.Builder
	if pre := skills.AutomationPreamble(true, skillIDs); pre != "" {
		b.WriteString(pre)
		b.WriteString("\n\n")
	}
	b.WriteString("Code review only. Do not run automated tests or ride/unlock flows on a phone.\n")
	b.WriteString("Review the checked-out source tree with the required skills above, not a pasted diff alone.\n")
	b.WriteString("End the summary with `verdict: pass` or `verdict: fail`.\n")
	b.WriteString(gitLabCommentFormatGuide)
	b.WriteString("If you are blocked or need a decision from the author, start the summary with `ask_user:` and write your questions in 简体中文.\n\n")
	fmt.Fprintf(&b, "Checked-out repository: %s\n", workDir)
	appendMRContext(&b, proj, ev, snap)
	return b.String()
}

func promptForDeskAutoTest(proj Project, ev Event, snap Snapshot, skillIDs []string, workDir, routeNote string) string {
	var b strings.Builder
	if pre := skills.AutomationPreambleDeskAutoTest(skillIDs); pre != "" {
		b.WriteString(pre)
		b.WriteString("\n\n")
	}
	b.WriteString("Automated PC backend web test only. Follow pc-auto-test for login, case generation/execution, screenshots, and the Markdown report.\n")
	b.WriteString("Use skill_read and skill_run on the checked-out merge request tree. Use webview_* when the skill drives pages inside Pinky's browser.\n")
	b.WriteString("Do not call phone_* tools.\n")
	b.WriteString("End the summary with `verdict: pass` or `verdict: fail` and list cases as `case: <name>: pass|fail`.\n")
	b.WriteString(gitLabCommentFormatGuide)
	if strings.TrimSpace(workDir) != "" {
		fmt.Fprintf(&b, "\nChecked-out repository: %s\n", workDir)
	}
	if routeNote != "" {
		b.WriteString("\nClassification: backend web — ")
		b.WriteString(routeNote)
		b.WriteString("\n")
	}
	appendMRContext(&b, proj, ev, snap)
	return b.String()
}

func promptForAutoTest(proj Project, ev Event, snap Snapshot, skillIDs []string, routes *approutes.Catalog, workDir, ragWarn string) string {
	var b strings.Builder
	if pre := skills.AutomationPreamble(false, skillIDs); pre != "" {
		b.WriteString(pre)
		b.WriteString("\n\n")
	}
	b.WriteString("Automated test only. You must do both:\n")
	b.WriteString("1. Run every required flow listed below on the phone. Each flow needs a summary line `flow: <name>: pass` or `flow: <name>: fail`.\n")
	b.WriteString("2. From the checked-out merge request source (not a pasted diff alone), skill_read and skill_run test-case-rag-plan to generate test cases, then run every generated case on the phone. Each generated case needs a line `case: <name>: pass` or `case: <name>: fail`.\n")
	if strings.TrimSpace(workDir) != "" {
		fmt.Fprintf(&b, "Checked-out repository: %s\n", workDir)
	}
	if ragWarn != "" {
		b.WriteString("\n")
		b.WriteString(ragWarn)
		b.WriteString("\nStill run every required flow above and report them; do not skip required flows because test-case-rag-plan is unavailable.\n")
	}
	b.WriteString("Use phone_launch only with the Android package name or iOS bundle id listed below — never the app's display name.\n")
	b.WriteString("End the summary with `verdict: pass` or `verdict: fail`.\n")
	b.WriteString(ridingTestDataRules)
	b.WriteString(gitLabCommentFormatGuide)
	b.WriteString("\n")
	for _, id := range launchIDs(proj, routes) {
		fmt.Fprintf(&b, "Launch id (package or bundle): %s\n", id)
	}
	if flows := strings.TrimSpace(proj.RequiredFlows); flows != "" {
		b.WriteString("Required flows:\n")
		b.WriteString(flows)
		b.WriteString("\n\n")
	}
	appendMRContext(&b, proj, ev, snap)
	return b.String()
}

func appendMRContext(b *strings.Builder, proj Project, ev Event, snap Snapshot) {
	fmt.Fprintf(b, "Project: %s\nMerge request !%d\nTitle: %s\nURL: %s\n\nDescription:\n%s\n", proj.Project, ev.IID, snap.Title, snap.URL, snap.Description)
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
}

func comment(summary, reportURL string) string {
	return pathComment("", summary, reportURL)
}
