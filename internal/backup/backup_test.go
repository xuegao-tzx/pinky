package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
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
	if err := os.MkdirAll(importDirs.Config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(importDirs.Data, 0o755); err != nil {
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
	v, err := k2.Get(ctx, secret.ModelKeyAccount("anthropic"))
	if err != nil || v != "sk-placeholder-test" {
		t.Fatalf("key: %v %q", err, v)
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

func TestManifestJSON(t *testing.T) {
	b, _ := json.Marshal(manifest{Format: FormatName, Version: 1})
	if !strings.Contains(string(b), "ohopinky-backup") {
		t.Fatalf("%s", b)
	}
}