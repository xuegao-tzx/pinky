package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const skillPythonDir = "skill-python"

var pythonDataDir string

// SetPythonDataDir points skill Python at Pinky's data folder (Application Support).
func SetPythonDataDir(dataDir string) {
	pythonDataDir = strings.TrimSpace(dataDir)
}

// PythonDataDir returns the configured Pinky data directory for skill Python.
func PythonDataDir() string {
	return pythonDataDir
}

func venvRoot() string {
	if pythonDataDir == "" {
		return ""
	}
	return filepath.Join(pythonDataDir, skillPythonDir)
}

func venvDir() string {
	root := venvRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, "venv")
}

func venvBin(name string) string {
	dir := venvDir()
	if dir == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "Scripts", name+".exe")
	}
	return filepath.Join(dir, "bin", name)
}

func appPythonPath() string {
	for _, name := range []string{"python3", "python"} {
		p := venvBin(name)
		if p == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// bootstrapPython finds a system interpreter only to create the app venv.
func bootstrapPython() string {
	candidates := []string{"/usr/bin/python3", "/bin/python3"}
	if home := os.Getenv("HOME"); home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".pyenv", "shims", "python3"),
			"/opt/homebrew/bin/python3",
			"/usr/local/bin/python3",
		)
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("python3"); err == nil {
		return p
	}
	return ""
}

// EnsureAppVenv creates Pinky's managed venv when missing.
func EnsureAppVenv(ctx context.Context) error {
	if py := appPythonPath(); py != "" {
		return nil
	}
	boot := bootstrapPython()
	if boot == "" {
		return errors.New("skills: no system python3 to bootstrap app venv")
	}
	root := venvRoot()
	if root == "" {
		return errors.New("skills: python data dir not configured")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, boot, "-m", "venv", venvDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("skills: create app venv: %w", err)
	}
	_ = out
	if appPythonPath() == "" {
		return errors.New("skills: app venv created but python missing")
	}
	diagLog().Info("skill python venv ready", "path", venvDir())
	return nil
}

func venvPipArgs(args ...string) ([]string, error) {
	if err := EnsureAppVenv(context.Background()); err != nil {
		return nil, err
	}
	py := appPythonPath()
	if py == "" {
		return nil, errors.New("skills: app python unavailable")
	}
	return append([]string{py, "-m", "pip"}, args...), nil
}

func requirementsMarker(skillID string, reqFile string) string {
	h := sha256.Sum256([]byte(skillID + "\n" + reqFile))
	return filepath.Join(venvRoot(), "markers", hex.EncodeToString(h[:8])+".ok")
}

func pipRequirementsInstalled(skillID, skillDir string) bool {
	req := filepath.Join(skillDir, "requirements.txt")
	return pipRequirementsFileInstalled(skillID, req)
}

func pipRequirementsFileInstalled(skillID, req string) bool {
	if _, err := os.Stat(req); err != nil {
		return true
	}
	if _, err := os.Stat(requirementsMarker(skillID, req)); err == nil {
		sum, err := fileSHA256(req)
		if err == nil {
			marker := requirementsMarker(skillID, req)
			if data, err := os.ReadFile(marker); err == nil && string(data) == sum {
				return true
			}
		}
	}
	return false
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RunPipInstallRequirements installs declared requirements.txt into the app venv.
func RunPipInstallRequirements(ctx context.Context, skillID, skillDir string) error {
	req := filepath.Join(skillDir, "requirements.txt")
	if _, err := os.Stat(req); err != nil {
		return fmt.Errorf("skills: requirements.txt missing")
	}
	args, err := venvPipArgs("install", "-r", req)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = skillDir
	cmd.Env = augmentPath(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("skills: pip install -r requirements.txt: %w", err)
	}
	_ = out
	sum, err := fileSHA256(req)
	if err != nil {
		return err
	}
	marker := requirementsMarker(skillID, req)
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(sum), 0o600)
}

func appVenvBinDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venvDir(), "Scripts")
	}
	return filepath.Join(venvDir(), "bin")
}