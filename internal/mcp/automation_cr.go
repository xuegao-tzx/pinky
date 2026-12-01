package mcp

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DIYgod/pinky/internal/reports"
)

type crListIn struct {
	Limit   int    `json:"limit,omitempty" jsonschema:"Maximum runs to return (default 30, max 200)."`
	Section string `json:"section,omitempty" jsonschema:"Filter: code_review, autotest, or all (default all)."`
}

type crIDIn struct {
	RunID string `json:"run_id" jsonschema:"Run id from automation_cr_list."`
}

func (s *Server) addAutomationCRTools(srv *sdk.Server) {
	read := &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolp(false)}

	sdk.AddTool(srv, &sdk.Tool{Name: "automation_cr_list", Title: "List automation CR runs",
		Description: "List merge-request automation history: 代码 CR and 自动化测试. Newest first. Each entry has run_id, project, mr_iid, section, status, time and a public report path when present.",
		InputSchema: schema[crListIn](nil), Annotations: read},
		func(ctx context.Context, req *sdk.CallToolRequest, in crListIn) (*sdk.CallToolResult, any, error) {
			return textResult(s.automationCRList(in), false), nil, nil
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "automation_cr_get", Title: "Automation CR run detail",
		Description: "Full summary and metadata for one run_id from automation_cr_list.",
		InputSchema: schema[crIDIn](nil), Annotations: read},
		func(ctx context.Context, req *sdk.CallToolRequest, in crIDIn) (*sdk.CallToolResult, any, error) {
			return s.automationCRGet(in.RunID), nil, nil
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "automation_cr_projects", Title: "List automation CR projects",
		Description: "GitLab projects wired for merge-request automation: paths, flags for code CR and auto test, devices and app ids. Tokens are omitted.",
		InputSchema: schema[struct{}](nil), Annotations: read},
		func(ctx context.Context, req *sdk.CallToolRequest, in struct{}) (*sdk.CallToolResult, any, error) {
			return textResult(s.automationCRProjects(), false), nil, nil
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "automation_cr_report_url", Title: "Automation CR report URL",
		Description: "Browser URL for a run's HTML report, rebased to the remote listener and including the access token when reports are configured.",
		InputSchema: schema[crIDIn](nil), Annotations: read},
		func(ctx context.Context, req *sdk.CallToolRequest, in crIDIn) (*sdk.CallToolResult, any, error) {
			return s.automationCRReportURL(in.RunID), nil, nil
		})
}

func (s *Server) crStore() AutomationCR {
	s.mu.Lock()
	p := s.cr
	s.mu.Unlock()
	return p
}

func crRunKind(section string) string {
	s := strings.TrimSpace(section)
	switch {
	case s == "代码 CR":
		return "code_review"
	case strings.Contains(s, "自动化测试"):
		return "autotest"
	default:
		return ""
	}
}

func crMatchSection(kind, filter string) bool {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" || filter == "all" {
		return true
	}
	switch filter {
	case "code_review", "cr", "review":
		return kind == "code_review"
	case "autotest", "auto_test", "test":
		return kind == "autotest"
	default:
		return true
	}
}

func (s *Server) automationCRList(in crListIn) string {
	p := s.crStore()
	if p == nil {
		return "error: automation cr is not configured"
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 30
	}
	if limit > 200 {
		limit = 200
	}
	projects := p.ListProjects()
	projByID := map[string]AutomationCRProject{}
	for _, proj := range projects {
		projByID[proj.ID] = proj
	}
	var b strings.Builder
	n := 0
	for _, run := range p.RecentRuns() {
		kind := crRunKind(run.Section)
		if run.Section == "" {
			kind = crRunKind(crRunSectionFromSummary(run.Summary))
		}
		if !crMatchSection(kind, in.Section) {
			continue
		}
		if n >= limit {
			break
		}
		n++
		proj := projByID[run.ProjectID]
		at := run.At.Local().Format(time.RFC3339)
		section := strings.TrimSpace(run.Section)
		if section == "" {
			section = crRunSectionFromSummary(run.Summary)
		}
		fmt.Fprintf(&b, "- run_id: %s\n  project: %s\n  gitlab: %s\n  mr_iid: %d\n  section: %s\n  kind: %s\n  status: %s\n  at: %s\n",
			run.ID, proj.Project, proj.BaseURL, run.MRIID, section, kind, run.Status, at)
		if pub := reports.PublicReportURL(run.ReportURL); pub != "" {
			fmt.Fprintf(&b, "  report_path: %s\n", pub)
		}
	}
	if n == 0 {
		return "runs: (none)"
	}
	fmt.Fprintf(&b, "count: %d\n", n)
	return strings.TrimRight(b.String(), "\n")
}

func crRunSectionFromSummary(summary string) string {
	if first, _, ok := strings.Cut(summary, "\n"); ok {
		return strings.TrimSpace(first)
	}
	return strings.TrimSpace(summary)
}

func (s *Server) automationCRGet(runID string) *sdk.CallToolResult {
	p := s.crStore()
	if p == nil {
		return textResult("error: automation cr is not configured", true)
	}
	run, ok := findCRRun(p, strings.TrimSpace(runID))
	if !ok {
		return textResult("error: unknown run_id\n"+runID, true)
	}
	proj := p.Project(run.ProjectID)
	var b strings.Builder
	section := strings.TrimSpace(run.Section)
	if section == "" {
		section = crRunSectionFromSummary(run.Summary)
	}
	fmt.Fprintf(&b, "run_id: %s\nproject: %s\ngitlab: %s\nproject_id: %s\nmr_iid: %d\nsection: %s\nkind: %s\nstatus: %s\nat: %s\n",
		run.ID, proj.Project, proj.BaseURL, run.ProjectID, run.MRIID, section, crRunKind(section), run.Status, run.At.Local().Format(time.RFC3339))
	if pub := reports.PublicReportURL(run.ReportURL); pub != "" {
		fmt.Fprintf(&b, "report_path: %s\n", pub)
	}
	b.WriteString("summary:\n")
	b.WriteString(strings.TrimSpace(run.Summary))
	if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	return textResult(strings.TrimRight(b.String(), "\n"), false)
}

func findCRRun(p AutomationCR, id string) (AutomationCRRun, bool) {
	if id == "" {
		return AutomationCRRun{}, false
	}
	for _, r := range p.RecentRuns() {
		if r.ID == id {
			return r, true
		}
	}
	return AutomationCRRun{}, false
}

func (s *Server) automationCRProjects() string {
	p := s.crStore()
	if p == nil {
		return "error: automation cr is not configured"
	}
	list := p.ListProjects()
	if len(list) == 0 {
		return "projects: (none)"
	}
	var b strings.Builder
	for i, proj := range list {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- id: %s\n  project: %s\n  gitlab: %s\n  code_review: %s\n  auto_test: %s\n",
			proj.ID, proj.Project, proj.BaseURL, strconv.FormatBool(proj.CodeReview), strconv.FormatBool(proj.AutoTest))
		if len(proj.AppIDs) > 0 {
			fmt.Fprintf(&b, "  app_ids: %s\n", strings.Join(proj.AppIDs, ", "))
		} else if strings.TrimSpace(proj.AppID) != "" {
			fmt.Fprintf(&b, "  app_id: %s\n", proj.AppID)
		}
		if len(proj.Devices) > 0 {
			fmt.Fprintf(&b, "  devices: %s\n", strings.Join(proj.Devices, ", "))
		}
		if rf := strings.TrimSpace(proj.RequiredFlows); rf != "" {
			fmt.Fprintf(&b, "  required_flows: %s\n", rf)
		}
	}
	fmt.Fprintf(&b, "count: %d\n", len(list))
	return strings.TrimRight(b.String(), "\n")
}

func (s *Server) automationCRReportURL(runID string) *sdk.CallToolResult {
	p := s.crStore()
	if p == nil {
		return textResult("error: automation cr is not configured", true)
	}
	run, ok := findCRRun(p, strings.TrimSpace(runID))
	if !ok {
		return textResult("error: unknown run_id\n"+runID, true)
	}
	pub := reports.PublicReportURL(run.ReportURL)
	if pub == "" {
		return textResult("error: this run has no report", true)
	}
	url := s.crReportAccessURL(pub)
	return textResult("report_url: "+url, false)
}

func (s *Server) crReportAccessURL(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	base := "http://127.0.0.1:7465"
	s.mu.Lock()
	rep, baseFn := s.reports, s.reportBase
	s.mu.Unlock()
	if baseFn != nil {
		if b := strings.TrimRight(strings.TrimSpace(baseFn()), "/"); b != "" {
			base = b
		}
	}
	if rep != nil {
		if id := reports.ReportIDFromURL(stored); id != "" {
			return rep.AccessURL(base, id)
		}
	}
	return reports.RebaseReportURL(base, stored)
}