package skills

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunInheritsSkillEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses printenv")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "env-skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: Env\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(t.TempDir(), "skill-env.json")
	libPath := filepath.Join(t.TempDir(), "skills.json")
	lib, err := Open(libPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Import(dir); err != nil {
		t.Fatal(err)
	}
	env, err := OpenEnvStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	const varName = "PINKY_SKILL_ENV_TEST"
	t.Setenv(varName, "")
	if err := env.Set("env", varName, "from-store"); err != nil {
		t.Fatal(err)
	}
	lib.SetEnvStore(env)
	res, err := lib.Run(context.Background(), "env", "printenv "+varName)
	if err != nil || res.Exit != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if !strings.Contains(res.Stdout, "from-store") {
		t.Fatalf("stdout %q", res.Stdout)
	}
}