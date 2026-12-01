package backup

import (
	"path/filepath"
	"testing"

	"github.com/DIYgod/pinky/internal/api"
)

func TestDataFilesIncludesSkillGlobalEnv(t *testing.T) {
	dirs := api.Dirs{Config: "/c", Data: "/d"}
	found := false
	for _, item := range dataFiles(dirs) {
		if item.zip == "data/skill-global-env.json" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("skill-global-env.json missing from backup dataFiles")
	}
	if !portableFiles["data/skill-global-env.json"] {
		t.Fatal("skill-global-env.json missing from portableFiles")
	}
	_ = filepath.Join
}