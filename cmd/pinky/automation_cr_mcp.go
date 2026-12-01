package main

import (
	"github.com/DIYgod/pinky/internal/gitlabhook"
	"github.com/DIYgod/pinky/internal/mcp"
)

type automationCRMCP struct{ *gitlabhook.Projects }

func (b *automationCRMCP) RecentRuns() []mcp.AutomationCRRun {
	if b == nil || b.Projects == nil {
		return nil
	}
	src := b.Projects.Recent()
	out := make([]mcp.AutomationCRRun, len(src))
	for i, r := range src {
		out[i] = mcp.AutomationCRRun{
			ID: r.ID, ProjectID: r.ProjectID, MRIID: r.MRIID, At: r.At,
			Status: r.Status, Section: r.Section, Summary: r.Summary, ReportURL: r.ReportURL,
		}
	}
	return out
}

func (b *automationCRMCP) ListProjects() []mcp.AutomationCRProject {
	if b == nil || b.Projects == nil {
		return nil
	}
	src := b.Projects.List()
	out := make([]mcp.AutomationCRProject, len(src))
	for i, p := range src {
		out[i] = crProjectToMCP(p)
	}
	return out
}

func (b *automationCRMCP) Project(id string) mcp.AutomationCRProject {
	if b == nil || b.Projects == nil {
		return mcp.AutomationCRProject{}
	}
	return crProjectToMCP(b.Projects.Project(id))
}

func crProjectToMCP(p gitlabhook.Project) mcp.AutomationCRProject {
	return mcp.AutomationCRProject{
		ID: p.ID, BaseURL: p.BaseURL, Project: p.Project, CodeReview: p.CodeReview, AutoTest: p.AutoTest,
		AppID: p.AppID, AppIDs: append([]string(nil), p.AppIDs...), Devices: append([]string(nil), p.Devices...),
		RequiredFlows: p.RequiredFlows,
	}
}

func (a *automation) mcpReview() mcp.AutomationCR {
	if a == nil || a.Projects == nil {
		return nil
	}
	return &automationCRMCP{Projects: a.Projects}
}