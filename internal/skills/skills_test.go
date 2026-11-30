package skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportEnableReadRun(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "webview-cdp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: WebView CDP\ndescription: Drive a page over CDP.\n---\n\nOpen the simulator, then lock the bike.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ping.sh"), []byte("#!/bin/sh\necho pong\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(filepath.Join(t.TempDir(), "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Import(root); err != nil {
		t.Fatal(err)
	}
	list := lib.List()
	if len(list) != 1 || list[0].ID != "webview-cdp" || !list[0].Enabled || !strings.Contains(list[0].Description, "CDP") {
		t.Fatalf("%+v", list)
	}
	if !strings.Contains(lib.Prompt(), "webview-cdp") {
		t.Fatal(lib.Prompt())
	}
	text, files, err := lib.Read("webview-cdp")
	if err != nil || !strings.Contains(text, "lock the bike") || len(files) < 2 {
		t.Fatalf("%s %v %v", text, files, err)
	}
	if err := lib.SetEnabled("webview-cdp", false); err != nil {
		t.Fatal(err)
	}
	if lib.Prompt() != "" {
		t.Fatal("a disabled skill is still in the prompt")
	}
	if err := lib.SetEnabled("webview-cdp", true); err != nil {
		t.Fatal(err)
	}
	res, err := lib.Run(context.Background(), "webview-cdp", "sh ping.sh")
	if err != nil || res.Exit != 0 || !strings.Contains(res.Stdout, "pong") {
		t.Fatalf("%+v %v", res, err)
	}
	again, err := Open(lib.path)
	if err != nil || len(again.List()) != 1 {
		t.Fatalf("%v %+v", err, again)
	}
	if again.List()[0].Dir == dir {
		t.Fatal("skill_read still uses the source folder")
	}
}

// The installed app stores absolute roots. Upgrade copies each one into
// the workspace, keeps the disabled set, and a second launch does not
// copy them again.
func TestMigrateInstalledRootsOnce(t *testing.T) {
	base := t.TempDir()
	vols := filepath.Join(base, "Volumes", "Work", "HellobikeAndroidAtlasApp", ".kiro", "skills")
	agents := filepath.Join(base, "Users", "hb28335", ".agents", "skills")
	names := []string{
		"riding-tools", "test-case-rag-plan", "h5-ai-auto-test",
		"code-review-client", "code-review-client-sentinel", "code-review-sentinel", "code-review-tool",
		"code-scanner-backend",
		"cr-correctness-checker", "cr-perf-security-checker", "cr-quality-checker", "cr-redline-checker", "cr-report-generator",
		"cr-spec-android", "cr-spec-flutter", "cr-spec-frontend-backend", "cr-spec-ios", "cr-spec-miniprogram-js", "cr-spec-taro-h5",
	}
	var roots []string
	for _, name := range names {
		parent := agents
		if name == "riding-tools" || name == "test-case-rag-plan" || name == "h5-ai-auto-test" {
			parent = vols
		}
		dir := filepath.Join(parent, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := "---\nname: " + name + "\ndescription: " + name + "\n---\n\nDo " + name + ".\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if name == "code-review-client" {
			nested := filepath.Join(dir, "extra")
			if err := os.MkdirAll(nested, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(nested, "SKILL.md"), []byte("---\nname: should-not-import\ndescription: nested\n---\n\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		roots = append(roots, dir)
	}
	data := filepath.Join(base, "Application Support", "OhoPinky")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"roots":    roots,
		"disabled": map[string]bool{"test-case-rag-plan": true},
	})
	path := filepath.Join(data, "skills.json")
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	list := lib.List()
	if len(list) != len(names) {
		t.Fatalf("skills: %d %+v", len(list), list)
	}
	byID := map[string]Skill{}
	for _, s := range list {
		byID[s.ID] = s
		if !strings.HasPrefix(s.Dir, filepath.Join(data, "skills")+string(os.PathSeparator)) {
			t.Errorf("%s dir %s is not in the workspace", s.ID, s.Dir)
		}
		if s.Source == "" || s.Source == s.Dir {
			t.Errorf("%s source %s", s.ID, s.Source)
		}
		if _, err := os.Stat(filepath.Join(s.Dir, "SKILL.md")); err != nil {
			t.Errorf("%s copy: %v", s.ID, err)
		}
	}
	if _, ok := byID["should-not-import"]; ok {
		t.Fatal("a nested SKILL.md became its own skill")
	}
	if byID["test-case-rag-plan"].Enabled {
		t.Fatal("test-case-rag-plan was disabled and must stay disabled")
	}
	for _, name := range names {
		if name == "test-case-rag-plan" {
			continue
		}
		if !byID[name].Enabled {
			t.Errorf("%s was disabled", name)
		}
	}
	if strings.Contains(lib.Prompt(), "code-review-tool") && strings.Contains(lib.Prompt(), "riding-tools") && strings.Contains(lib.Prompt(), "test-case-rag-plan") {
		t.Fatal("a disabled skill was offered to the model")
	}
	if !strings.Contains(lib.Prompt(), "id: riding-tools") || !strings.Contains(lib.Prompt(), "id: code-review-tool") {
		t.Fatalf("enabled skills missing from the prompt:\n%s", lib.Prompt())
	}
	marker := filepath.Join(byID["riding-tools"].Dir, "MARKER")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.List()) != len(names) {
		t.Fatalf("second launch: %d skills", len(again.List()))
	}
	got := map[string]Skill{}
	for _, s := range again.List() {
		got[s.ID] = s
	}
	if got["riding-tools"].Dir != byID["riding-tools"].Dir || got["code-review-tool"].Dir != byID["code-review-tool"].Dir {
		t.Fatalf("restart changed the copy: %+v", got["riding-tools"])
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "keep" {
		t.Fatalf("restart recopied over the workspace: %v %q", err, b)
	}
	if got["test-case-rag-plan"].Enabled {
		t.Fatal("disabled flag lost on restart")
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), `"roots"`) {
		t.Fatalf("skills.json still depends on roots:\n%s", saved)
	}
	ents, err := os.ReadDir(filepath.Join(data, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != len(names) {
		t.Fatalf("workspace folders: %d", len(ents))
	}
}

func TestDropCodeReviewTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skills.json")
	raw := []byte("{\n  \"disabled\": {\"riding-tools\": true},\n  \"code_review\": {\"code-review-tool\": true},\n  \"code_review_set\": {\"code-review-tool\": true}\n}\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "code_review") {
		t.Fatalf("tags kept:\n%s", saved)
	}
	if !strings.Contains(string(saved), "riding-tools") {
		t.Fatalf("disabled flag lost:\n%s", saved)
	}
}
