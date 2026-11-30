package gitlabhook

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateGitLabThenAddProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-cr.json")
	raw := `{
  "projects": [{
    "id": "old",
    "base_url": "https://gitlab.hellobike.cn",
    "project": "group/app",
    "token": "glpat-saved",
    "secret": "sekret",
    "code_review": true,
    "auto_test": true,
    "app_id": "Hello",
    "required_flows": "unlock"
  }]
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	base, has := p.GitLab()
	if base != "https://gitlab.hellobike.cn" || !has || !p.Ready() {
		t.Fatalf("gitlab %q has=%v", base, has)
	}
	list := p.List()
	if len(list) != 1 || list[0].Project != "group/app" || list[0].Token != "glpat-saved" || !list[0].CodeReview || list[0].AppID != "Hello" {
		t.Fatalf("kept project: %+v", list)
	}
	added, err := p.Add(Draft{Project: "group/other", CodeReview: true})
	if err != nil {
		t.Fatal(err)
	}
	if added.BaseURL != "https://gitlab.hellobike.cn" || added.Token != "glpat-saved" || added.Project != "group/other" {
		t.Fatalf("new project should use the instance: %+v", added)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"base_url": "https://gitlab.hellobike.cn"`) || !strings.Contains(string(body), "glpat-saved") {
		t.Fatalf("file lost the instance:\n%s", body)
	}
	if _, err := p.Update(added.ID, Draft{Project: "group/renamed", AutoTest: true, AppID: "Hello", RequiredFlows: "pay"}); err != nil {
		t.Fatal(err)
	}
	var found Project
	for _, proj := range p.List() {
		if proj.ID == added.ID {
			found = proj
		}
	}
	if found.Project != "group/renamed" || found.Token != "glpat-saved" || found.BaseURL != "https://gitlab.hellobike.cn" || !found.AutoTest {
		t.Fatalf("edited project: %+v", found)
	}
}

func TestProjectDevices(t *testing.T) {
	p, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetGitLab("https://gitlab.example.com", "test-token"); err != nil {
		t.Fatal(err)
	}
	proj, err := p.Add(Draft{Project: "group/app", AutoTest: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetDevices(proj.ID, []string{"pixel", " pixel", ""}); err != nil {
		t.Fatal(err)
	}
	got := p.List()
	if len(got) != 1 || len(got[0].Devices) != 1 || got[0].Devices[0] != "pixel" || got[0].Token != "test-token" {
		t.Fatalf("%+v", got)
	}
	if _, err := p.Update(proj.ID, Draft{Project: "group/app", AutoTest: true, AppID: "Hello"}); err != nil {
		t.Fatal(err)
	}
	if devs := p.List()[0].Devices; len(devs) != 1 || devs[0] != "pixel" {
		t.Fatalf("edit dropped devices: %+v", p.List()[0])
	}
	if err := p.SetDevices(proj.ID, nil); err != nil {
		t.Fatal(err)
	}
	if len(p.List()[0].Devices) != 0 {
		t.Fatalf("clear: %+v", p.List()[0].Devices)
	}
	r := &Runner{Phones: func() []Handset {
		return []Handset{{ID: "pixel", Name: "Pixel", Online: false}, {ID: "ipad", Name: "iPad", Online: true}}
	}}
	if _, problem := r.testPhones(Project{AutoTest: true}); !strings.Contains(problem, "没有选择") {
		t.Fatalf("none chosen: %q", problem)
	}
	if _, problem := r.testPhones(Project{Devices: []string{"pixel"}}); !strings.Contains(problem, "不在线") || strings.Contains(problem, "ipad") {
		t.Fatalf("offline: %q", problem)
	}
	online, problem := r.testPhones(Project{Devices: []string{"ipad"}})
	if problem != "" || len(online) != 1 || online[0] != "ipad" {
		t.Fatalf("online %v %q", online, problem)
	}
}

func TestSaveGitLabKeepsProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-cr.json")
	raw := `{
  "public_base": "http://10.0.0.8:7465",
  "gitlab": {"base_url": "https://gitlab.hellobike.cn", "token": "saved-token"},
  "projects": [{
    "id": "8c74c8b1da05",
    "project": "Warrior/AppHelloMiniBrand",
    "secret": "project-secret",
    "code_review": true,
    "auto_test": true,
    "app_id": "Hello",
    "devices": ["pixel"],
    "required_flows": "unlock"
  }],
  "runs": [{"id": "r1", "project_id": "8c74c8b1da05", "mr_iid": 7058, "summary": "older run"}]
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetGitLab("https://gitlab.hellobike.cn", ""); err != nil {
		t.Fatal(err)
	}
	list := p.List()
	if len(list) != 1 || list[0].ID != "8c74c8b1da05" || list[0].Secret != "project-secret" || list[0].Token != "saved-token" {
		t.Fatalf("project after save: %+v", list)
	}
	if len(list[0].Devices) != 1 || list[0].Devices[0] != "pixel" || list[0].Apps()[0] != "Hello" {
		t.Fatalf("devices or apps: %+v", list[0])
	}
	runs := p.Recent()
	if len(runs) != 1 || runs[0].MRIID != 7058 {
		t.Fatalf("runs: %+v", runs)
	}
	if _, err := p.Update("missing", Draft{Project: "group/other"}); err == nil || len(p.List()) != 1 {
		t.Fatalf("missing update: %v list %d", err, len(p.List()))
	}
}

func TestSeveralGitLabs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automation-cr.json")
	raw := `{
  "projects": [
    {"id": "a", "base_url": "https://gitlab.hellobike.cn", "project": "Warrior/App", "token": "token-a", "secret": "sa", "app_id": "One"},
    {"id": "b", "base_url": "https://gitlab.example.com", "project": "other/app", "token": "token-b", "secret": "sb"}
  ],
  "runs": [{"id": "r", "project_id": "a", "mr_iid": 3, "summary": "kept"}]
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Instances(); len(got) != 2 {
		t.Fatalf("instances: %+v", got)
	}
	list := p.List()
	if len(list) != 2 || list[0].Token != "token-a" || list[1].Token != "token-b" || list[0].Secret != "sa" {
		t.Fatalf("projects: %+v", list)
	}
	if err := p.UpdateInstance(list[0].InstanceID, "https://gitlab.hellobike.cn", "token-a2"); err != nil {
		t.Fatal(err)
	}
	if again := p.List(); again[0].Token != "token-a2" || again[1].Token != "token-b" || again[1].Project != "other/app" {
		t.Fatalf("other gitlab changed: %+v", again)
	}
	if err := p.DeleteInstance(list[0].InstanceID); !errors.Is(err, ErrInstanceHasProjects) {
		t.Fatalf("deleted a gitlab that still has a project: %v", err)
	}
	if len(p.List()) != 2 || len(p.Recent()) != 1 {
		t.Fatal("delete removed projects or runs")
	}
	if err := p.Remove(list[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteInstance(list[1].InstanceID); err != nil {
		t.Fatal(err)
	}
	if len(p.Instances()) != 1 || p.List()[0].ID != "a" {
		t.Fatalf("left: %+v %+v", p.Instances(), p.List())
	}
}

func TestPromptListsChosenApps(t *testing.T) {
	s := promptForAutoTest(Project{AppIDs: []string{"Hello", "Other"}, AutoTest: true}, Event{IID: 9, Title: "t"}, Snapshot{Title: "t"}, []string{"test-case-rag-plan"}, nil, "/tmp/mr-tree", "")
	if !strings.Contains(s, "Launch id (package or bundle): Hello") || !strings.Contains(s, "Launch id (package or bundle): Other") {
		t.Fatalf("prompt:\n%s", s)
	}
	if !strings.Contains(s, "skill_read") || !strings.Contains(s, "test-case-rag-plan") {
		t.Fatalf("prompt missing skills:\n%s", s)
	}
}

func TestReviewPromptChecksOut(t *testing.T) {
	s := promptForReview(Project{}, Event{IID: 3}, Snapshot{Title: "t"}, "/tmp/mr-work", []string{"code-review-tool"})
	if !strings.Contains(s, "/tmp/mr-work") || !strings.Contains(s, "skill_read") || strings.Contains(s, "Required flows") {
		t.Fatalf("prompt:\n%s", s)
	}
}

func TestAutoTestNeedsApps(t *testing.T) {
	if autoTestAppsProblem(Project{}) == "" {
		t.Fatal("empty apps should fail")
	}
	if autoTestAppsProblem(Project{AppIDs: []string{"Hello"}}) != "" {
		t.Fatal("configured apps should pass")
	}
}

func TestProjectBeforeGitLab(t *testing.T) {
	p, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Add(Draft{Project: "group/app"}); err == nil {
		t.Fatal("a project was added before GitLab was configured")
	}
	if err := p.SetGitLab("https://gitlab.hellobike.cn", "glpat-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Add(Draft{Project: "https://gitlab.hellobike.cn/group/app"}); err != nil {
		t.Fatal(err)
	}
	if got := p.List(); len(got) != 1 || got[0].Project != "group/app" || got[0].Token != "glpat-new" {
		t.Fatalf("%+v", got)
	}
}
