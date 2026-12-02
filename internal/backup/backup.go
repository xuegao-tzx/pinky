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

var errZipSlip = errors.New("backup: archive path escapes destination")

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
	if err := exportSkills(zw, dirs.Data); err != nil && !errors.Is(err, os.ErrNotExist) {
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
		{filepath.Join(dirs.Data, "automation-cr.json"), "data/automation-cr.json"},
		{filepath.Join(dirs.Data, "memory.json"), "data/memory.json"},
		{filepath.Join(dirs.Data, "model-apis.json"), "data/model-apis.json"},
		{filepath.Join(dirs.Data, "schedules.json"), "data/schedules.json"},
		{filepath.Join(dirs.Data, "skill-check.json"), "data/skill-check.json"},
		{filepath.Join(dirs.Data, "skill-env.json"), "data/skill-env.json"},
		{filepath.Join(dirs.Data, "skill-global-env.json"), "data/skill-global-env.json"},
		{filepath.Join(dirs.Data, "dingtalk-bot.json"), "data/dingtalk-bot.json"},
	}
}

var portableFiles = map[string]bool{
	"config/settings.json":     true,
	"config/app-routes.yaml":   true,
	"data/skills.json":         true,
	"data/automation-cr.json":  true,
	"data/memory.json":         true,
	"data/model-apis.json":     true,
	"data/schedules.json":      true,
	"data/skill-check.json":    true,
	"data/skill-env.json":          true,
	"data/skill-global-env.json":   true,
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
	configAbs, err := filepath.Abs(dirs.Config)
	if err != nil {
		return err
	}
	dataAbs, err := filepath.Abs(dirs.Data)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "ohopinky-import-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	stageConfig := filepath.Join(stage, "config")
	stageData := filepath.Join(stage, "data")
	if err := os.MkdirAll(stageConfig, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(stageData, 0o755); err != nil {
		return err
	}
	foundVersion := false
	var filesToExtract []struct{ zip, dest string }
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if name == "version.json" {
			foundVersion = true
			continue
		}
		if name == "secrets.json" {
			continue
		}
		var dest string
		switch {
		case portableFiles[name]:
			if strings.HasPrefix(name, "config/") {
				dest, err = safeDest(stageConfig, strings.TrimPrefix(name, "config/"))
			} else {
				dest, err = safeDest(stageData, strings.TrimPrefix(name, "data/"))
			}
		case strings.HasPrefix(name, "data/skills/"):
			rel := strings.TrimPrefix(name, "data/")
			dest, err = safeDest(stageData, rel)
		default:
			continue
		}
		if err != nil {
			return err
		}
		filesToExtract = append(filesToExtract, struct{ zip, dest string }{name, dest})
	}
	if !foundVersion {
		return errBadArchive
	}
	var sec secretsFile
	if err := readJSON(zr, "secrets.json", &sec); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Fail before touching live dirs (e.g. bad zip path or corrupt member).
	for _, pair := range filesToExtract {
		if err := extractFile(zr, pair.zip, pair.dest); err != nil {
			return err
		}
	}
	if err := applyStaging(stage, configAbs, dataAbs); err != nil {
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

// safeDest joins rel under base and rejects paths that escape base.
func safeDest(base, rel string) (string, error) {
	rel = filepath.FromSlash(strings.TrimPrefix(rel, "/"))
	if rel == "" || rel == "." {
		return "", errZipSlip
	}
	if filepath.IsAbs(rel) {
		return "", errZipSlip
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errZipSlip
	}
	dest := filepath.Join(base, clean)
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(baseAbs, destAbs)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errZipSlip
	}
	return destAbs, nil
}

func applyStaging(stage, configAbs, dataAbs string) error {
	stageConfig := filepath.Join(stage, "config")
	stageData := filepath.Join(stage, "data")
	for name := range portableFiles {
		var src string
		var dest string
		switch {
		case strings.HasPrefix(name, "config/"):
			src = filepath.Join(stageConfig, filepath.FromSlash(strings.TrimPrefix(name, "config/")))
			dest, _ = safeDest(configAbs, strings.TrimPrefix(name, "config/"))
		case strings.HasPrefix(name, "data/"):
			src = filepath.Join(stageData, filepath.FromSlash(strings.TrimPrefix(name, "data/")))
			dest, _ = safeDest(dataAbs, strings.TrimPrefix(name, "data/"))
		default:
			continue
		}
		if _, err := os.Stat(src); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if err := atomicReplaceFile(src, dest); err != nil {
			return err
		}
	}
	stageSkills := filepath.Join(stageData, "skills")
	if err := replaceSkillsTree(stageSkills, filepath.Join(dataAbs, "skills")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return rebuildSkillsJSON(dataAbs)
}

func atomicReplaceFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + ".importing"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dest)
}

func replaceSkillsTree(src, dest string) error {
	st, err := os.Stat(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Empty backup skills tree: remove imported skills on this machine.
			return os.RemoveAll(dest)
		}
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("backup: skills tree not a directory")
	}
	parent := filepath.Dir(dest)
	tag := filepath.Base(dest) + ".import-" + fmt.Sprintf("%d", time.Now().UnixNano())
	staged := filepath.Join(parent, tag)
	if err := copyDir(src, staged); err != nil {
		os.RemoveAll(staged)
		return err
	}
	_ = os.RemoveAll(dest)
	if err := os.Rename(staged, dest); err != nil {
		os.RemoveAll(staged)
		return err
	}
	return nil
}

func copyDir(src, dest string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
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

type skillImportRec struct {
	Source string `json:"source"`
	Dir    string `json:"dir,omitempty"`
}

type skillImportState struct {
	Imports  []skillImportRec `json:"imports,omitempty"`
	Disabled map[string]bool  `json:"disabled,omitempty"`
}

func exportSkills(zw *zip.Writer, dataDir string) error {
	ws := filepath.Join(dataDir, "skills")
	added := map[string]bool{}
	addPrefix := func(root, zipPrefix string) error {
		if root == "" {
			return nil
		}
		st, err := os.Stat(root)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return nil
		}
		zipPrefix = strings.TrimSuffix(zipPrefix, "/")
		if added[zipPrefix] {
			return nil
		}
		added[zipPrefix] = true
		return addTree(zw, root, zipPrefix)
	}
	if err := addPrefix(ws, "data/skills"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var st skillImportState
	if err := readJSONFile(filepath.Join(dataDir, "skills.json"), &st); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, im := range st.Imports {
		dir := strings.TrimSpace(im.Dir)
		if dir == "" {
			continue
		}
		rel := filepath.Base(filepath.Clean(dir))
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		if strings.HasPrefix(filepath.Clean(dir), filepath.Clean(ws)+string(os.PathSeparator)) {
			if relPath, err := filepath.Rel(ws, dir); err == nil {
				rel = filepath.ToSlash(relPath)
			}
		}
		if err := addPrefix(dir, "data/skills/"+filepath.ToSlash(rel)); err != nil {
			return err
		}
	}
	manifest, err := buildPortableSkillsJSON(dataDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if manifest != nil {
		if err := writeJSON(zw, "data/skills.json", manifest); err != nil {
			return err
		}
	}
	return nil
}

func skillWorkspace(dataDir string) string {
	return filepath.Join(dataDir, "skills")
}

func hasSkillMD(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "SKILL.md"))
	return err == nil && !st.IsDir()
}

// buildPortableSkillsJSON writes skills.json for a backup: one import per
// skill folder under data/skills, with Dir and Source pointing at the copy
// in the archive (not the machine that exported it).
func buildPortableSkillsJSON(dataDir string) (*skillImportState, error) {
	ws := skillWorkspace(dataDir)
	var prior skillImportState
	_ = readJSONFile(filepath.Join(dataDir, "skills.json"), &prior)
	var imports []skillImportRec
	if entries, err := os.ReadDir(ws); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(ws, e.Name())
			if !hasSkillMD(dir) {
				continue
			}
			imports = append(imports, skillImportRec{Source: dir, Dir: dir})
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// Keep imports listed in skills.json even when the tree lives elsewhere
	// (exportSkills copies those trees into data/skills/<name>).
	if len(imports) == 0 {
		seen := map[string]bool{}
		for _, im := range prior.Imports {
			name := skillFolderName(dataDir, im)
			if name == "" || seen[name] {
				continue
			}
			dir := filepath.Join(ws, name)
			if !hasSkillMD(dir) {
				continue
			}
			seen[name] = true
			imports = append(imports, skillImportRec{Source: dir, Dir: dir})
		}
	}
	if len(imports) == 0 && len(prior.Imports) == 0 && len(prior.Disabled) == 0 {
		return nil, os.ErrNotExist
	}
	out := &skillImportState{Imports: imports, Disabled: prior.Disabled}
	if len(out.Disabled) == 0 {
		out.Disabled = nil
	}
	return out, nil
}

func skillFolderName(dataDir string, im skillImportRec) string {
	ws := skillWorkspace(dataDir)
	for _, p := range []string{strings.TrimSpace(im.Dir), strings.TrimSpace(im.Source)} {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if st, err := os.Stat(clean); err != nil || !st.IsDir() {
			continue
		}
		if rel, err := filepath.Rel(ws, clean); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
		return filepath.Base(clean)
	}
	if d := strings.TrimSpace(im.Dir); d != "" {
		return filepath.Base(filepath.Clean(d))
	}
	return filepath.Base(filepath.Clean(strings.TrimSpace(im.Source)))
}

func rebuildSkillsJSON(dataDir string) error {
	manifest, err := buildPortableSkillsJSON(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	path := filepath.Join(dataDir, "skills.json")
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".importing"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSONFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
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