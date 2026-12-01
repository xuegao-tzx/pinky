package mcp

import (
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeCR struct {
	runs     []AutomationCRRun
	projects []AutomationCRProject
}

func (f *fakeCR) RecentRuns() []AutomationCRRun          { return f.runs }
func (f *fakeCR) ListProjects() []AutomationCRProject    { return f.projects }
func (f *fakeCR) Project(id string) AutomationCRProject  { return AutomationCRProject{ID: id, Project: "group/app", BaseURL: "https://gitlab.example"} }

func TestAutomationCRTools(t *testing.T) {
	f := &fakeCR{
		projects: []AutomationCRProject{{ID: "p1", Project: "group/app", BaseURL: "https://gitlab.example", CodeReview: true, AutoTest: true}},
		runs: []AutomationCRRun{
			{ID: "run-cr", ProjectID: "p1", MRIID: 42, Status: "done", Section: "代码 CR", Summary: "代码 CR\n## 结论\nOK",
				ReportURL: "http://127.0.0.1:7465/r/mr-test/index.html", At: time.Now()},
			{ID: "run-test", ProjectID: "p1", MRIID: 43, Status: "done", Section: "自动化测试", Summary: "自动化测试\n- step 1", At: time.Now()},
		},
	}
	s := New(nil, "test")
	s.SetAutomation(Automation{Review: f})

	list := s.automationCRList(crListIn{Section: "code_review"})
	if !strings.Contains(list, "run-cr") || strings.Contains(list, "run-test") {
		t.Fatalf("list filter: %s", list)
	}
	listAll := s.automationCRList(crListIn{})
	if !strings.Contains(listAll, "run-test") {
		t.Fatalf("list all: %s", listAll)
	}

	get := s.automationCRGet("run-cr")
	text := toolText(get)
	if get.IsError || !strings.Contains(text, "## 结论") {
		t.Fatalf("get: %+v", get)
	}
	projText := s.automationCRProjects()
	if !strings.Contains(projText, "group/app") {
		t.Fatalf("projects: %s", projText)
	}
	urlRes := s.automationCRReportURL("run-cr")
	if urlRes.IsError {
		t.Fatalf("report url: %+v", urlRes)
	}
	if !strings.Contains(toolText(urlRes), "report_url:") {
		t.Fatalf("report url: %+v", urlRes)
	}
}

func toolText(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, ct := range res.Content {
		if tc, ok := ct.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}