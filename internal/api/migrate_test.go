package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateCopiesSettingsAndSkipsLock(t *testing.T) {
	old := t.TempDir()
	next := t.TempDir()
	os.WriteFile(filepath.Join(old, "settings.json"), []byte("{}\n"), 0o600)
	os.WriteFile(filepath.Join(old, "skills.json"), []byte("{}\n"), 0o600)
	os.MkdirAll(filepath.Join(old, "webview"), 0o755)
	os.WriteFile(filepath.Join(old, "webview", "webview.json"), []byte("{}\n"), 0o600)
	os.WriteFile(filepath.Join(old, "pinky.lock"), []byte("1\n"), 0o600)
	os.WriteFile(filepath.Join(old, "pinky.sock"), []byte("nope"), 0o600)
	os.WriteFile(filepath.Join(old, "pinky.db"), []byte("db"), 0o600)
	os.WriteFile(filepath.Join(old, "rules.yaml"), []byte("rules\n"), 0o600)

	migrateDir(next, old)
	if _, err := os.Stat(filepath.Join(next, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(next, "skills.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(next, "webview", "webview.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(next, "rules.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(next, "pinky.lock")); !os.IsNotExist(err) {
		t.Fatal("copied the lock")
	}
	if _, err := os.Stat(filepath.Join(next, "pinky.sock")); !os.IsNotExist(err) {
		t.Fatal("copied the socket")
	}
	if _, err := os.Stat(filepath.Join(next, "pinky.db")); err != nil {
		t.Fatal("database was not copied while the lock was free")
	}

	os.WriteFile(filepath.Join(old, "settings.json"), []byte("{\"changed\":true}\n"), 0o600)
	migrateDir(next, old)
	b, _ := os.ReadFile(filepath.Join(next, "settings.json"))
	if string(b) != "{}\n" {
		t.Fatalf("settings overwritten: %s", b)
	}
}

func TestMigrateSkipsDatabaseWhileLocked(t *testing.T) {
	if legacyLocked(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("a missing lock is held")
	}
	old := t.TempDir()
	next := filepath.Join(t.TempDir(), "new")
	os.WriteFile(filepath.Join(old, "settings.json"), []byte("{}\n"), 0o600)
	os.WriteFile(filepath.Join(old, "pinky.db"), []byte("db"), 0o600)
	os.WriteFile(filepath.Join(old, "pinky.db-wal"), []byte("wal"), 0o600)
	held, err := lock(filepath.Join(old, "pinky.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if !legacyLocked(filepath.Join(old, "pinky.lock")) {
		t.Skip("this system does not report a held lock")
	}
	migrateDir(next, old)
	if _, err := os.Stat(filepath.Join(next, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(next, "pinky.db")); !os.IsNotExist(err) {
		t.Fatal("copied the database while the old app holds the lock")
	}
	if _, err := os.Stat(filepath.Join(next, "pinky.db-wal")); !os.IsNotExist(err) {
		t.Fatal("copied the wal while the old app holds the lock")
	}
}
