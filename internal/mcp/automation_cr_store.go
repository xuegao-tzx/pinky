package mcp

import "time"

// AutomationCRRun is one merge-request automation run for MCP tools.
type AutomationCRRun struct {
	ID        string
	ProjectID string
	MRIID     int
	At        time.Time
	Status    string
	Section   string
	Summary   string
	ReportURL string
}

// AutomationCRProject is a GitLab project configured for automation.
type AutomationCRProject struct {
	ID            string
	BaseURL       string
	Project       string
	CodeReview    bool
	AutoTest      bool
	AppID         string
	AppIDs        []string
	Devices       []string
	RequiredFlows string
}

// AutomationCR lists automation runs and projects without pulling in
// gitlabhook (which would cycle-import mcp).
type AutomationCR interface {
	RecentRuns() []AutomationCRRun
	ListProjects() []AutomationCRProject
	Project(id string) AutomationCRProject
}