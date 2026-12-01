package gateway

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/history"
	"github.com/DIYgod/pinky/internal/reports"
)

func TestTaskUsageOnRelease(t *testing.T) {
	dir := t.TempDir()
	g, _ := newTestGateway(t, func(o *Options) { o.DataDir = dir; o.TrustNewAgents = true; o.NoScreenshots = true })
	s := g.OpenSession(AgentInfo{Name: "Pinky", Client: "pinky test", Trusted: true})
	t.Cleanup(s.Close)
	ctx := context.Background()
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Count tokens"}), StatusSettled)
	mustStatus(t, s.Release(ctx, ReleaseRequest{
		Outcome: OutcomeDone, Summary: "Done.",
		InputTokens: 1200, OutputTokens: 300, UsageKnown: true,
	}), StatusSettled)
	g.rec.flush()
	store, err := history.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks, err := store.Tasks(ctx, history.Query{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	rec := tasks[0]
	if !rec.UsageKnown || rec.InputTokens != 1200 || rec.OutputTokens != 300 || rec.Tokens != 1500 {
		t.Fatalf("usage: %+v", rec)
	}
	hist, err := g.History(ctx, HistoryQuery{})
	if err != nil || len(hist) != 1 {
		t.Fatalf("history: %+v %v", hist, err)
	}
	if !hist[0].UsageKnown || hist[0].Tokens != 1500 {
		t.Fatalf("view: %+v", hist[0])
	}
}

func TestTaskReportOnRelease(t *testing.T) {
	dir := t.TempDir()
	rep, err := reports.Open(filepath.Join(dir, "reports"))
	if err != nil {
		t.Fatal(err)
	}
	g, _ := newTestGateway(t, func(o *Options) { o.DataDir = dir; o.TrustNewAgents = true; o.NoScreenshots = true })
	g.SetReports(rep, func() string { return "http://127.0.0.1:9191" })
	s := g.OpenSession(AgentInfo{Name: "Pinky", Client: "pinky test", Trusted: true})
	t.Cleanup(s.Close)
	ctx := context.Background()
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Write a report"}), StatusSettled)
	mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: OutcomeDone, Summary: "Finished."}), StatusSettled)
	g.rec.flush()
	store, err := history.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks, err := store.Tasks(ctx, history.Query{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	if u := tasks[0].ReportURL; u == "" || !strings.Contains(u, "/reports/") || strings.Contains(u, "?t=") {
		t.Fatalf("report url: %q", u)
	}
	url, err := g.TaskReportURL(ctx, tasks[0].ID)
	if err != nil || !strings.Contains(url, "?t=") {
		t.Fatalf("TaskReportURL: %q %v", url, err)
	}
}