package api

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// migrateDir copies a previous folder into newDir once. A folder that
// already has settings.json is left alone. The lock and the socket are
// not copied. While another process holds the old lock, the database is
// left behind so a half-written copy is not the only one.
func migrateDir(newDir, oldDir string) {
	if newDir == "" || oldDir == "" || newDir == oldDir || hasSettings(newDir) {
		return
	}
	st, err := os.Stat(oldDir)
	if err != nil || !st.IsDir() {
		return
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return
	}
	skipDB := legacyLocked(filepath.Join(oldDir, "pinky.lock"))
	_ = copyTree(oldDir, newDir, skipDB)
}

func hasSettings(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "settings.json"))
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

func copyTree(oldDir, newDir string, skipDB bool) error {
	return filepath.WalkDir(oldDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(oldDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		base := filepath.Base(path)
		if base == "pinky.lock" || base == "pinky.sock" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if skipDB && (base == "pinky.db" || base == "pinky.db-wal" || base == "pinky.db-shm") {
			return nil
		}
		dest := filepath.Join(newDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if _, err := os.Stat(dest); err == nil {
			return nil
		}
		return copyRegular(path, dest, info.Mode().Perm())
	})
}

func copyRegular(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		os.Remove(tmp)
		return closeErr
	}
	return os.Rename(tmp, dst)
}
