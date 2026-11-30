package main

import (
	"context"
	"testing"

	"github.com/DIYgod/pinky/internal/pilot"
	"github.com/DIYgod/pinky/internal/reports"
	"github.com/DIYgod/pinky/ui"
)

func TestWireReportHTMLSetsRenderer(t *testing.T) {
	st, err := reports.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var cfg ui.Settings
	cfg.AskPinky = true
	WireReportHTML(st, func() (pilot.Config, bool) {
		return cfg.PilotConfig(), cfg.AskPinky
	}, func(context.Context, string) (string, error) {
		return "", nil
	}, nil)
	// Smoke: Write still works with renderer configured (falls back without model).
	_, err = st.Write("http://127.0.0.1:7465", reports.Input{ID: "t", Prompt: "p", Status: "done", Summary: "ok"})
	if err != nil {
		t.Fatal(err)
	}
}