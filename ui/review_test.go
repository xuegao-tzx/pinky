package ui

import (
	"testing"

	"github.com/DIYgod/pinky/internal/gitlabhook"
)

func TestReviewEditState(t *testing.T) {
	st := &reviewState{showProj: true, projInst: "g2", projID: "other", showInst: true}
	a := &app{}
	proj := gitlabhook.Project{ID: "p1", InstanceID: "g1", Project: "group/app", CodeReview: true, AutoTest: true, AppIDs: []string{"Hello"}}
	a.editProject(st, proj)
	if !st.showProj || st.projID != "p1" || st.projInst != "g1" {
		t.Fatalf("edit state: %+v", st)
	}
	if st.showInst {
		t.Fatal("instance form should close")
	}
	if !st.apps["Hello"] {
		t.Fatal("app picks not loaded")
	}
}