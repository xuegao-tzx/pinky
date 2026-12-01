package gateway

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/history"
	"github.com/DIYgod/pinky/internal/reports"
)

// SetReports serves finished-task HTML pages at base on the remote listener.
func (g *Gateway) SetReports(rep *reports.Store, base func() string) {
	g.mu.Lock()
	g.reports, g.reportBase = rep, base
	g.mu.Unlock()
}

// reportBaseURL is where a browser opens a report page.
func (g *Gateway) reportBaseURL() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.reportBaseURLLocked()
}

// reportBaseURLLocked is reportBaseURL with g.mu held.
func (g *Gateway) reportBaseURLLocked() string {
	base := "http://127.0.0.1:7465"
	if g.reportBase != nil {
		if b := strings.TrimRight(strings.TrimSpace(g.reportBase()), "/"); b != "" {
			base = b
		}
	}
	return base
}

// TaskReportURL returns the H5 report for a finished task, writing one when
// none is stored yet.
func (g *Gateway) TaskReportURL(ctx context.Context, taskID string) (string, error) {
	g.mu.Lock()
	store, rep := g.store, g.reports
	g.mu.Unlock()
	if store == nil || rep == nil {
		return "", fmt.Errorf("reports are not available")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return "", fmt.Errorf("empty task id")
	}
	rec, ok, err := store.Task(ctx, taskID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("unknown task")
	}
	if u := strings.TrimSpace(rec.ReportURL); u != "" {
		return g.reportAccessURL(u), nil
	}
	steps, err := store.Steps(ctx, taskID)
	if err != nil {
		return "", err
	}
	url, err := g.writeHistoryReport(ctx, store, rep, rec, steps)
	if err != nil {
		return "", err
	}
	if url == "" {
		return "", fmt.Errorf("report could not be written")
	}
	if err := store.SetTaskReportURL(ctx, taskID, reports.PublicReportURL(url)); err != nil {
		return "", err
	}
	return g.reportAccessURL(url), nil
}

// ReportAccessURL adds the private report token for browser use. Public URLs are safe to display.
func (g *Gateway) ReportAccessURL(public string) string {
	return g.reportAccessURL(public)
}

func (g *Gateway) reportAccessURL(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	if strings.Contains(stored, "?t=") {
		return stored
	}
	g.mu.Lock()
	rep := g.reports
	g.mu.Unlock()
	if rep == nil {
		return stored
	}
	id := reports.ReportIDFromURL(stored)
	if id == "" {
		return stored
	}
	return rep.AccessURL(g.reportBaseURL(), id)
}

// maybeWriteTaskReportLocked writes the H5 report for a task ending. The
// caller holds g.mu.
func (g *Gateway) maybeWriteTaskReportLocked(t *task) string {
	if t == nil || t.id == "" || t.ended.IsZero() {
		return ""
	}
	rep := g.reports
	if rep == nil {
		return ""
	}
	in := reportInputOf(t, t.summary)
	shots := g.reportShotsLocked(g.store, t)
	base := g.reportBaseURLLocked()
	link, err := rep.Write(base, reports.Input{ID: in.ID, Prompt: in.Prompt, Status: in.Status, Summary: in.Summary,
		Started: in.Started, Ended: in.Ended, Elapsed: in.Ended.Sub(in.Started), Steps: in.Steps, Shots: shots,
		Kind: reports.KindSession})
	if err != nil {
		g.log.Warn("task report", "task", t.id, "err", err)
		return ""
	}
	return link.PublicURL
}

func (g *Gateway) writeHistoryReport(ctx context.Context, store *history.Store, rep *reports.Store, rec history.Task, steps []history.Step) (string, error) {
	in := reportInputOfHistory(rec, steps)
	shots, err := historyReportShots(ctx, store, steps)
	if err != nil {
		return "", err
	}
	base := g.reportBaseURL()
	ended := rec.Ended
	if ended.IsZero() {
		ended = rec.Started
	}
	link, err := rep.Write(base, reports.Input{ID: in.ID, Prompt: in.Prompt, Status: in.Status, Summary: in.Summary,
		Started: rec.Started, Ended: ended, Elapsed: ended.Sub(rec.Started), Steps: in.Steps, Shots: shots})
	if err != nil {
		return "", err
	}
	return link.PublicURL, nil
}

func (g *Gateway) reportShotsLocked(store *history.Store, t *task) []string {
	if store == nil {
		return nil
	}
	ctx := context.Background()
	shots, err := shotsOfSteps(ctx, store, stepViewsToHistory(t.id, t.steps))
	if err != nil {
		g.log.Warn("task report shots", "task", t.id, "err", err)
		return nil
	}
	return shots
}

type reportInput struct {
	ID, Prompt, Status, Summary string
	Started, Ended              time.Time
	Steps                       []reports.Step
}

func reportInputOf(t *task, summary string) reportInput {
	if summary == "" {
		summary = t.summary
	}
	return reportInput{
		ID: t.id, Prompt: t.title, Status: taskReportStatus(t.outcome, t.state), Summary: summary,
		Started: t.started, Ended: t.ended, Steps: reportStepsOfViews(t.steps),
	}
}

func reportInputOfHistory(rec history.Task, steps []history.Step) reportInput {
	state := TaskState(rec.State)
	return reportInput{
		ID: rec.ID, Prompt: rec.Title, Status: taskReportStatus(rec.Outcome, state), Summary: rec.Summary,
		Started: rec.Started, Ended: rec.Ended, Steps: reportStepsOfHistory(steps),
	}
}

func taskReportStatus(outcome string, state TaskState) string {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case OutcomeDone, "partial":
		return "done"
	case OutcomeFailed:
		return "failed"
	case OutcomeStopped, OutcomePaused, "cancelled", "canceled":
		return "cancelled"
	}
	switch state {
	case TaskDone:
		return "done"
	case TaskFailed:
		return "failed"
	case TaskStopped, TaskPaused:
		return "cancelled"
	default:
		return "done"
	}
}

func reportStepsOfViews(steps []StepView) []reports.Step {
	out := make([]reports.Step, 0, len(steps))
	for _, st := range steps {
		out = append(out, reports.Step{At: st.At, Tool: st.Tool, Status: st.Status, Output: st.Text})
	}
	return out
}

func reportStepsOfHistory(steps []history.Step) []reports.Step {
	out := make([]reports.Step, 0, len(steps))
	for _, st := range steps {
		out = append(out, reports.Step{At: st.Started, Tool: st.Tool, Intent: st.Intent, Status: st.Status, Output: st.Text,
			Skill: strings.HasPrefix(st.Tool, "skill_")})
	}
	return out
}

func stepViewsToHistory(taskID string, steps []StepView) []history.Step {
	out := make([]history.Step, 0, len(steps))
	for _, st := range steps {
		out = append(out, history.Step{TaskID: taskID, Index: st.Index, Tool: st.Tool, Args: st.Args, Text: st.Text,
			Status: st.Status, Started: st.At, Elapsed: st.Elapsed, Before: st.Before, After: st.After})
	}
	return out
}

func shotsOfSteps(ctx context.Context, store *history.Store, steps []history.Step) ([]string, error) {
	seen := map[string]bool{}
	var shots []string
	for _, st := range steps {
		for _, id := range []string{st.Before, st.After} {
			if id == "" || seen[id] {
				continue
			}
			path, err := store.MediaPath(ctx, id)
			if err != nil {
				continue
			}
			seen[id] = true
			shots = append(shots, path)
		}
	}
	return shots, nil
}

func historyReportShots(ctx context.Context, store *history.Store, steps []history.Step) ([]string, error) {
	return shotsOfSteps(ctx, store, steps)
}