package ui

import (
	"fmt"
	"strings"

	mg "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/gitlabhook"
	"github.com/DIYgod/pinky/internal/reports"
)

func crRunSection(run gitlabhook.Run) string {
	if s := strings.TrimSpace(run.Section); s != "" {
		return s
	}
	if first, _, ok := strings.Cut(run.Summary, "\n"); ok {
		return strings.TrimSpace(first)
	}
	return strings.TrimSpace(run.Summary)
}

func crRunSummaryMarkdown(run gitlabhook.Run) string {
	section := crRunSection(run)
	sum := strings.TrimSpace(run.Summary)
	if section != "" && strings.TrimSpace(run.Section) != "" {
		if body, ok := strings.CutPrefix(sum, section+"\n"); ok {
			return strings.TrimSpace(body)
		}
	}
	return sum
}

func activityCrMarkdown(c *mg.Context, md string) {
	md = strings.TrimSpace(md)
	if md == "" {
		return
	}
	mg.Scroll(c).Grow(1).FillWidth().Children(func() {
		markdown.View(c, md, nil)
	})
}

func tabKind(on bool) btnKind {
	if on {
		return btnPrimary
	}
	return btnDefault
}

func (a *app) activityCrList(c *mg.Context) {
	p := pal(c)
	st := &a.act
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		mg.Text(c, locales.SettingsAutomationUnavailable()).FontSize(fsSmall).TextColor(p.ink3)
		return
	}
	runs := au.Review.Recent()
	projects := au.Review.List()
	if len(runs) == 0 {
		emptyWell(c, icHistory, locales.ActivityCrEmpty(), nil)
		return
	}
	now := c.Now()
	group := ""
	for _, run := range runs {
		run := run
		if g := dayLabel(run.At, now); g != group {
			group = g
			pad := float32(sp4)
			if group == dayLabel(runs[0].At, now) {
				pad = sp1
			}
			mg.Text(c, group).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink3).Padding(pad, rowInset, 6, rowInset)
		}
		at := run.At.Local()
		section := crRunSection(run)
		title := fmt.Sprintf("!%d", run.MRIID)
		sub := strings.Join(nonBlank(section, at.Format("15:04")), " · ")
		for _, proj := range projects {
			if proj.ID == run.ProjectID {
				title = proj.Project + " · !" + fmt.Sprint(run.MRIID)
				sub = strings.Join(nonBlank(section, proj.BaseURL, at.Format("15:04")), " · ")
				break
			}
		}
		on := st.crSel == run.ID
		row := mg.ButtonBase(c.Key("cr-"+run.ID)).Padding(10, sp3, 10, rowInset).Radius(rControl).Gap(sp3).AlignItems(mg.Center).Justify(mg.Start).FillWidth().Label(title)
		if on && !st.pickMode {
			row.Background(p.bg3)
			selectionMark(c, row)
		} else if row.Hovered() {
			row.Background(p.bg2)
		}
		if row.Clicked() && !st.pickMode {
			st.crSel, st.crDetail = run.ID, "overview"
		}
		row.Children(func() {
			if st.pickMode {
				if st.picked == nil {
					st.picked = map[string]bool{}
				}
				deletable := gitlabhook.RunDeletable(run)
				picked := st.picked[run.ID]
				if mg.Checkbox(c.Key("cr-pick-"+run.ID), &picked, "").Disabled(!deletable).Shrink(0).Changed() {
					st.picked[run.ID] = picked && deletable
				}
			}
			mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				mg.Text(c, title).FontSize(fsBody).FontWeight(fwSemibold).SingleLine()
				mg.Text(c, sub).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
			})
		})
	}
	if st.crSel == "" && len(runs) > 0 {
		st.crSel = runs[0].ID
	}
}

func (a *app) activityCrDetail(c *mg.Context) {
	p := pal(c)
	st := &a.act
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	var run *gitlabhook.Run
	for _, r := range au.Review.Recent() {
		if r.ID == st.crSel {
			run = &r
			break
		}
	}
	if run == nil {
		mg.Text(c, locales.ActivityChooseCr()).FontSize(fsBody).TextColor(p.ink3).AlignSelf(mg.Center).Margin(sp8, 0, 0, 0)
		return
	}
	if st.crDetail == "" {
		st.crDetail = "overview"
	}
	mg.Row(c).Gap(6).Children(func() {
		if button(c.Key("cr-det-overview"), locales.ActivityCrOverview(), btnOpt{small: true, kind: tabKind(st.crDetail == "overview")}).Clicked() {
			st.crDetail = "overview"
		}
		if button(c.Key("cr-det-log"), locales.ActivityCrLog(), btnOpt{small: true, kind: tabKind(st.crDetail == "log")}).Clicked() {
			st.crDetail = "log"
		}
	})
	projName := run.ProjectID
	for _, proj := range au.Review.List() {
		if proj.ID == run.ProjectID {
			projName = proj.Project
		}
	}
	mg.Text(c, fmt.Sprintf("%s · !%d", projName, run.MRIID)).FontSize(fsHeadline).FontWeight(fwSemibold)
	at := run.At.Local()
	when := dayLabel(at, c.Now()) + " " + at.Format("15:04")
	mg.Text(c, when).FontSize(fsCaption).TextColor(p.ink3)
	if st.crDetail == "overview" {
		if s := crRunSection(*run); s != "" && run.Section != "" {
			mg.Text(c, s).FontSize(fsBody).FontWeight(fwSemibold)
		}
		activityCrMarkdown(c, crRunSummaryMarkdown(*run))
		if pub := reports.PublicReportURL(run.ReportURL); pub != "" {
			mg.Row(c).Gap(8).Children(func() {
				if button(c, locales.ActivityReportOpen(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
					url := pub
					if tr, ok := a.api.(taskReporter); ok {
						url = tr.ReportAccessURL(pub)
					}
					openURL(c, url, func(error) {})
				}
				if button(c, locales.ActivityReportCopy(), btnOpt{small: true}).Clicked() {
					a.copy(c, pub, locales.ActivityReportCopied())
				}
			})
		}
		return
	}
	if s := strings.TrimSpace(run.Section); s != "" {
		mg.Text(c, s).FontSize(fsBody).FontWeight(fwSemibold)
	}
	activityCrMarkdown(c, strings.TrimSpace(run.Summary))
	if pub := reports.PublicReportURL(run.ReportURL); pub != "" {
		mg.Text(c, pub).FontSize(fsCaption).TextColor(p.ink3).Selectable()
	}
}