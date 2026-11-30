// Package backup exports and imports a portable OhoPinky configuration archive.
package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/api"
)

const (
	FormatName    = "ohopinky-backup"
	FormatVersion = 1
)

// Keychain reads and writes model API keys for export/import.
type Keychain interface {
	Has(account string) bool
	Get(ctx context.Context, account string) (string, error)
	Save(account, value string) error
}

type manifest struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Created string `json:"created"`
}

type secretsFile struct {
	Secrets []secretEntry `json:"secrets"`
}

type secretEntry struct {
	Account string `json:"account"`
	Value   string `json:"value"`
}

var errBadArchive = errors.New("backup: invalid or unsupported archive")

// Export writes a complete portable backup to destPath.
func Export(ctx context.Context, destPath string, dirs api.Dirs, keys Keychain, modelAccounts []string) error {
	if strings.TrimSpace(destPath) == "" {
		return fmt.Errorf("backup: empty path")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	man := manifest{Format: FormatName, Version: FormatVersion, Created: time.Now().UTC().Format(time.RFC3339)}
	if err := writeJSON(zw, "version.json", man); err != nil {
		return err
	}
	for _, item := range dataFiles(dirs) {
		if err := addFile(zw, item.src, item.zip); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
	}
	skillsRoot := filepath.Join(dirs.Data, "skills")
	if err := addTree(zw, skillsRoot, "data/skills"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var sec secretsFile
	for _, acct := range modelAccounts {
		acct = strings.TrimSpace(acct)
		if acct == "" || keys == nil || !keys.Has(acct) {
			continue
		}
		val, err := keys.Get(ctx, acct)
		if err != nil || strings.TrimSpace(val) == "" {
			continue
		}
		sec.Secrets = append(sec.Secrets, secretEntry{Account: acct, Value: val})
	}
	if len(sec.Secrets) > 0 {
		if err := writeJSON(zw, "secrets.json", sec); err != nil {
			return err
		}
	}
	return zw.Close()
}

type fileItem struct {
	src, zip string
}

func dataFiles(dirs api.Dirs) []fileItem {
	return []fileItem{
		{filepath.Join(dirs.Config, "settings.json"), "config/settings.json"},
		{filepath.Join(dirs.Config, "app-routes.yaml"), "config/app-routes.yaml"},
		{filepath.Join(dirs.Data, "skills.json"), "data/skills.json"},
		{filepath.Join(dirs.Data, "automation-cr.json"), "data/automation-cr.json"},
		{filepath.Join(dirs.Data, "memory.json"), "data/memory.json"},
		{filepath.Join(dirs.Data, "model-apis.json"), "data/model-apis.json"},
		{filepath.Join(dirs.Data, "schedules.json"), "data/schedules.json"},
	}
}

// Import restores a backup from archivePath into dirs and keychain.
func Import(ctx context.Context, archivePath string, dirs api.Dirs, keys Keychain) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	var man manifest
	if err := readJSON(zr, "version.json", &man); err != nil {
		return errBadArchive
	}
	if man.Format != FormatName || man.Version != FormatVersion {
		return fmt.Errorf("%w: format %q version %d", errBadArchive, man.Format, man.Version)
	}
	restore := map[string]string{
		"config/settings.json":     filepath.Join(dirs.Config, "settings.json"),
		"config/app-routes.yaml":   filepath.Join(dirs.Config, "app-routes.yaml"),
		"data/skills.json":         filepath.Join(dirs.Data, "skills.json"),
		"data/automation-cr.json":  filepath.Join(dirs.Data, "automation-cr.json"),
		"data/memory.json":         filepath.Join(dirs.Data, "memory.json"),
		"data/model-apis.json":     filepath.Join(dirs.Data, "model-apis.json"),
		"data/schedules.json":      filepath.Join(dirs.Data, "schedules.json"),
	}
	foundVersion := false
	var filesToRestore []struct{ name, dest string }
	for _, f := range zr.File {
		if f.Name == "version.json" {
			foundVersion = true
			continue
		}
		if dest, ok := restore[f.Name]; ok {
			filesToRestore = append(filesToRestore, struct{ name, dest string }{f.Name, dest})
			continue
		}
		if strings.HasPrefix(f.Name, "data/skills/") {
			rel := strings.TrimPrefix(f.Name, "data/")
			dest := filepath.Join(dirs.Data, filepath.FromSlash(rel))
			filesToRestore = append(filesToRestore, struct{ name, dest string }{f.Name, dest})
		}
	}
	if !foundVersion {
		return errBadArchive
	}
	for _, pair := range filesToRestore {
		if err := extractFile(zr, pair.name, pair.dest); err != nil {
			return err
		}
	}
	var sec secretsFile
	if err := readJSON(zr, "secrets.json", &sec); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if keys != nil {
		for _, e := range sec.Secrets {
			if strings.TrimSpace(e.Account) == "" || strings.TrimSpace(e.Value) == "" {
				continue
			}
			if err := keys.Save(e.Account, e.Value); err != nil {
				return err
			}
		}
	}
	_ = ctx
	return nil
}

func writeJSON(zw *zip.Writer, name string, v any) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func readJSON(zr *zip.ReadCloser, name string, v any) error {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		return json.NewDecoder(rc).Decode(v)
	}
	return os.ErrNotExist
}

func addFile(zw *zip.Writer, src, zipName string) error {
	src = strings.TrimSpace(src)
	if src == "" {
		return nil
	}
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if st.IsDir() {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	w, err := zw.Create(zipName)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}

func addTree(zw *zip.Writer, root, zipPrefix string) error {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return addFile(zw, path, zipPrefix+"/"+filepath.ToSlash(rel))
	})
}

func extractFile(zr *zip.ReadCloser, name, dest string) error {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, rc)
		return err
	}
	return fmt.Errorf("backup: missing %s", name)
}