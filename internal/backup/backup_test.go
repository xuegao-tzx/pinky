package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/api"
	"github.com/DIYgod/pinky/internal/secret"
)

type memKeychain struct {
	m map[string]string
}

func (m *memKeychain) Has(account string) bool {
	_, ok := m.m[account]
	return ok
}

func (m *memKeychain) Get(_ context.Context, account string) (string, error) {
	if v, ok := m.m[account]; ok {
		return v, nil
	}
	return "", secret.ErrNotFound
}

func (m *memKeychain) Save(account, value string) error {
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[account] = value
	return nil
}

func TestBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	dst := t.TempDir()
	dirs := api.Dirs{Config: filepath.Join(src, "config"), Data: filepath.Join(src, "data")}
	for _, d := range []string{dirs.Config, dirs.Data, filepath.Join(dirs.Data, "skills")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dirs.Config, "settings.json"), []byte(`{"ask_pinky":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.Config, "app-routes.yaml"), []byte("apps: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ path, body string }{
		{filepath.Join(dirs.Data, "skills.json"), `{}`},
		{filepath.Join(dirs.Data, "automation-cr.json"), `{"projects":[{"project":"group/app","token":"glpat-PLACEHOLDER"}]}`},
		{filepath.Join(dirs.Data, "memory.json"), `[]`},
	} {
		if err := os.WriteFile(pair.path, []byte(pair.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dirs.Data, "skills", "SKILL.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	k := &memKeychain{m: map[string]string{secret.ModelKeyAccount("anthropic"): "sk-placeholder-test"}}
	archive := filepath.Join(t.TempDir(), "test.ohopinky.zip")
	if err := Export(ctx, archive, dirs, k, []string{secret.ModelKeyAccount("anthropic")}); err != nil {
		t.Fatal(err)
	}
	importDirs := api.Dirs{Config: filepath.Join(dst, "config"), Data: filepath.Join(dst, "data")}
	for _, d := range []string{importDirs.Config, importDirs.Data, filepath.Join(importDirs.Data, "skills", "leftover")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(importDirs.Data, "skills", "leftover", "OLD.md"), []byte("gone"), 0o644); err != nil {
		t.Fatal(err)
	}
	k2 := &memKeychain{m: map[string]string{}}
	if err := Import(ctx, archive, importDirs, k2); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(importDirs.Config, "settings.json"))
	if err != nil || !strings.Contains(string(got), "ask_pinky") {
		t.Fatalf("settings: %v %q", err, got)
	}
	cr, _ := os.ReadFile(filepath.Join(importDirs.Data, "automation-cr.json"))
	if !strings.Contains(string(cr), "PLACEHOLDER") {
		t.Fatalf("cr: %s", cr)
	}
	skill, _ := os.ReadFile(filepath.Join(importDirs.Data, "skills", "SKILL.md"))
	if !strings.Contains(string(skill), "demo") {
		t.Fatal("skill tree")
	}
	if _, err := os.Stat(filepath.Join(importDirs.Data, "skills", "leftover", "OLD.md")); !os.IsNotExist(err) {
		t.Fatal("leftover skill should be removed")
	}
	v, err := k2.Get(ctx, secret.ModelKeyAccount("anthropic"))
	if err != nil || v != "sk-placeholder-test" {
		t.Fatalf("key: %v %q", err, v)
	}
}

func TestImportRejectsZipSlip(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "escaped.txt")
	dirs := api.Dirs{Config: filepath.Join(t.TempDir(), "config"), Data: filepath.Join(t.TempDir(), "data")}
	_ = os.MkdirAll(dirs.Config, 0o755)
	_ = os.MkdirAll(dirs.Data, 0o755)
	marker := []byte(`{"intact":true}`)
	if err := os.WriteFile(filepath.Join(dirs.Config, "settings.json"), marker, 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "evil.zip")
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	_ = writeJSON(zw, "version.json", manifest{Format: FormatName, Version: FormatVersion})
	w, _ := zw.Create("data/skills/../../escaped.txt")
	_, _ = w.Write([]byte("pwn"))
	zw.Close()
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Import(context.Background(), archive, dirs, nil)
	if err == nil {
		t.Fatal("expected zip slip error")
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatal("wrote outside data dir")
	}
	got, _ := os.ReadFile(filepath.Join(dirs.Config, "settings.json"))
	if !bytes.Equal(got, marker) {
		t.Fatalf("settings changed: %q", got)
	}
}

func TestImportFailsBeforeApplyLeavesDestIntact(t *testing.T) {
	dirs := api.Dirs{Config: filepath.Join(t.TempDir(), "config"), Data: filepath.Join(t.TempDir(), "data")}
	_ = os.MkdirAll(dirs.Config, 0o755)
	_ = os.MkdirAll(dirs.Data, 0o755)
	marker := []byte(`{"before_import":true}`)
	if err := os.WriteFile(filepath.Join(dirs.Config, "settings.json"), marker, 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "bad-secrets.zip")
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	_ = writeJSON(zw, "version.json", manifest{Format: FormatName, Version: FormatVersion})
	w, _ := zw.Create("config/settings.json")
	_, _ = w.Write([]byte(`{"after_import":true}`))
	w, _ = zw.Create("secrets.json")
	_, _ = w.Write([]byte(`{not json`))
	zw.Close()
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Import(context.Background(), archive, dirs, nil); err == nil {
		t.Fatal("expected secrets parse error")
	}
	got, _ := os.ReadFile(filepath.Join(dirs.Config, "settings.json"))
	if !bytes.Equal(got, marker) {
		t.Fatalf("settings changed: %q", got)
	}
}

func TestImportRejectsUnknownVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	_ = writeJSON(zw, "version.json", manifest{Format: FormatName, Version: 99})
	zw.Close()
	f.Close()
	err = Import(context.Background(), path, api.Dirs{Config: t.TempDir(), Data: t.TempDir()}, &memKeychain{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestImportRejectsTruncated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.zip")
	if err := os.WriteFile(path, []byte("not-a-zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Import(context.Background(), path, api.Dirs{Config: t.TempDir(), Data: t.TempDir()}, nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestSafeDestRejectsEscape(t *testing.T) {
	base := t.TempDir()
	_, err := safeDest(base, "skills/../../../outside")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestBackupIncludesEverySkillImportDir(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	dirs := api.Dirs{Config: filepath.Join(src, "config"), Data: filepath.Join(src, "data")}
	for _, d := range []string{dirs.Config, dirs.Data, filepath.Join(dirs.Data, "skills"), filepath.Join(dirs.Data, "skills", "riding-tools")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dirs.Config, "settings.json"), []byte(`{}`), 0o644)
	rag := filepath.Join(src, "external", "test-case-rag-plan")
	if err := os.MkdirAll(filepath.Join(rag, "output"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rag, "SKILL.md"), []byte("# rag\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rag, "output", "cases.md"), []byte("cases\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillsJSON := fmt.Sprintf(`{"imports":[{"source":%q,"dir":%q}]}`, rag, rag)
	if err := os.WriteFile(filepath.Join(dirs.Data, "skills.json"), []byte(skillsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "skills.ohopinky.zip")
	if err := Export(ctx, archive, dirs, nil, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var skillFiles int
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "data/skills/test-case-rag-plan/") {
			skillFiles++
		}
	}
	if skillFiles < 2 {
		t.Fatalf("expected test-case-rag-plan tree in zip, got %d files", skillFiles)
	}
}

func TestImportRebuildsSkillsJSONPaths(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	dirs := api.Dirs{Config: filepath.Join(src, "config"), Data: filepath.Join(src, "data")}
	for _, d := range []string{dirs.Config, dirs.Data, filepath.Join(dirs.Data, "skills", "demo-skill")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dirs.Config, "settings.json"), []byte(`{}`), 0o644)
	if err := os.WriteFile(filepath.Join(dirs.Data, "skills", "demo-skill", "SKILL.md"), []byte("---\nname: demo\ndescription: x\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := "/var/other/demo-skill"
	skillsJSON := fmt.Sprintf(`{"imports":[{"source":%q,"dir":%q}],"disabled":{"demo":true}}`, other, other)
	if err := os.WriteFile(filepath.Join(dirs.Data, "skills.json"), []byte(skillsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "portable.ohopinky.zip")
	if err := Export(ctx, archive, dirs, nil, nil); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	importDirs := api.Dirs{Config: filepath.Join(dst, "config"), Data: filepath.Join(dst, "data")}
	if err := Import(ctx, archive, importDirs, nil); err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(importDirs.Data, "skills", "demo-skill")
	raw, err := os.ReadFile(filepath.Join(importDirs.Data, "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st skillImportState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Imports) != 1 || st.Imports[0].Dir != wantDir || st.Imports[0].Source != wantDir {
		t.Fatalf("imports: %+v want dir %s", st.Imports, wantDir)
	}
	if !st.Disabled["demo"] {
		t.Fatal("disabled flag lost")
	}
	if _, err := os.Stat(filepath.Join(wantDir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
}

func TestManifestJSON(t *testing.T) {
	b, _ := json.Marshal(manifest{Format: FormatName, Version: 1})
	if !strings.Contains(string(b), "ohopinky-backup") {
		t.Fatalf("%s", b)
	}
}