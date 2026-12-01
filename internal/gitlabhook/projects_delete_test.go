package gitlabhook

import (
	"path/filepath"
	"testing"
)

func TestDeleteRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cr.json")
	p, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p.AddRun(Run{ID: "a", Summary: "one"})
	p.AddRun(Run{ID: "b", Summary: "two"})
	n, err := p.DeleteRuns([]string{"a", "missing"})
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	runs := p.Recent()
	if len(runs) != 1 || runs[0].ID != "b" {
		t.Fatalf("%+v", runs)
	}
}