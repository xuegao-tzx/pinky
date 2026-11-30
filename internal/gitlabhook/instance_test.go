package gitlabhook

import (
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
