package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/gitlabhook"
)

// reviewState is the Automation CR form.
type reviewState struct {
	base, project, token, appID, flows, publicBase string
	codeReview, autoTest                           bool
	note                                           string
	editing                                        string
}

func (a *app) reviewPage(c *mg.Context) {
	p := pal(c)
	pageHeader(c, func() { pageTitle(c, locales.CrTitle()) })
	mg.Scroll(c).Grow(1).MinHeight(0).Padding(28, 40).Children(func() {
		mg.Column(c).MaxWidth(720).Gap(16).Children(func() {
			mg.Text(c, locales.CrDesc()).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2)
			mg.Text(c, locales.CrRecommended()).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2)
			mg.Text(c, locales.CrSSL()).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink3)
			au := a.opt.Automation
			if au == nil || au.Review == nil {
				mg.Text(c, locales.SettingsAutomationUnavailable()).FontSize(fsSmall).TextColor(p.ink2)
				return
			}
			st := &a.cr
			if st.base == "" && st.editing == "" {
				st.base = gitlabhook.DefaultBase
			}
			if st.note != "" {
				mg.Text(c, st.note).FontSize(fsSmall).TextColor(p.ink2)
			}
			addr := a.settings.RemoteAddr
			if addr == "" {
				addr = DefaultRemoteAddr
			}
			hook := gitlabhook.WebhookURL(au.Review.PublicBase(), addr)
			a.copyRow(c, locales.CrWebhook(), hook, hook, locales.CrCopy(), locales.CrCopied(), false)
			group(c).Children(func() {
				settingRow(c, locales.CrPublicBase(), locales.CrPublicBaseDesc(), false, func() {
					mg.TextInput(c.Key("cr-public"), &st.publicBase).Placeholder(gitlabhook.Origin("", addr)).Width(280)
				})
				settingRow(c, locales.CrBase(), "", false, func() {
					mg.TextInput(c.Key("cr-base"), &st.base).Width(280)
				})
				settingRow(c, locales.CrProject(), locales.CrProjectHint(), false, func() {
					mg.TextInput(c.Key("cr-project"), &st.project).Width(280)
				})
				settingRow(c, locales.CrToken(), locales.CrTokenHint(), false, func() {
					mg.TextInput(c.Key("cr-token"), &st.token).Width(220)
				})
				settingRow(c, locales.CrCodeReview(), "", false, func() {
					word := locales.SettingsSkillsOff()
					if st.codeReview {
						word = locales.SettingsSkillsOn()
					}
					if button(c, word, btnOpt{small: true}).Clicked() {
						st.codeReview = !st.codeReview
					}
				})
				settingRow(c, locales.CrAutoTest(), locales.CrAutoTestDesc(), false, func() {
					word := locales.SettingsSkillsOff()
					if st.autoTest {
						word = locales.SettingsSkillsOn()
					}
					if button(c, word, btnOpt{small: true}).Clicked() {
						st.autoTest = !st.autoTest
					}
				})
				if st.autoTest {
					settingRow(c, locales.CrApp(), "", false, func() {
						mg.TextInput(c.Key("cr-app"), &st.appID).Width(180)
						if au.Routes != nil {
							var names []string
							for _, app := range au.Routes.List() {
								names = append(names, app.Name)
							}
							if len(names) > 0 {
								mg.Text(c, strings.Join(names, ", ")).FontSize(fsCaption).TextColor(p.ink3)
							}
						}
					})
					settingRow(c, locales.CrFlows(), locales.CrFlowsHint(), false, func() {
						mg.TextInput(c.Key("cr-flows"), &st.flows).Width(280)
					})
				}
				settingRow(c, "", "", true, func() {
					label := locales.CrAdd()
					if st.editing != "" {
						label = locales.CrSave()
					}
					if button(c, label, btnOpt{small: true, kind: btnPrimary}).Clicked() {
						a.saveReview(st)
					}
				})
			})
			list := au.Review.List()
			if len(list) == 0 {
				mg.Text(c, locales.CrEmpty()).FontSize(fsSmall).TextColor(p.ink3)
			}
			for _, proj := range list {
				proj := proj
				group(c).Children(func() {
					settingRow(c, proj.Project, proj.BaseURL, false, func() {
						mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
							if button(c, locales.CrSave(), btnOpt{small: true}).Clicked() {
								st.editing = proj.ID
								st.base, st.project, st.token = proj.BaseURL, proj.Project, ""
								st.codeReview, st.autoTest = proj.CodeReview, proj.AutoTest
								st.appID, st.flows = proj.AppID, proj.RequiredFlows
							}
							if button(c, locales.CrRemove(), btnOpt{small: true}).Clicked() {
								if err := au.Review.Remove(proj.ID); err != nil {
									st.note = err.Error()
								}
							}
						})
					})
					flags := locales.CrCodeReview()
					if proj.CodeReview {
						flags += " · " + locales.SettingsSkillsOn()
					}
					if proj.AutoTest {
						flags += " · " + locales.CrAutoTest()
						if proj.AppID != "" {
							flags += " " + proj.AppID
						}
					}
					settingRow(c, flags, proj.RequiredFlows, false, nil)
					settingRow(c, locales.CrSecret(), locales.CrSecretDesc(), false, func() {
						mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
							mg.Text(c, proj.Secret).Font("monospace").FontSize(12).Selectable()
							if button(c, "", btnOpt{small: true, icon: icCopy, label: locales.CrCopy()}).Clicked() {
								a.copy(c, proj.Secret, locales.CrCopied())
							}
							if button(c, locales.CrRegenerate(), btnOpt{small: true}).Clicked() {
								if _, err := au.Review.RegenerateSecret(proj.ID); err != nil {
									st.note = err.Error()
								}
							}
						})
					})
					settingRow(c, locales.CrWebhook(), hook, true, func() {
						if button(c, "", btnOpt{small: true, icon: icCopy, label: locales.CrCopy()}).Clicked() {
							a.copy(c, hook, locales.CrCopied())
						}
					})
				})
			}
			runs := au.Review.Recent()
			mg.Text(c, locales.CrRuns()).FontSize(fsHeadline).FontWeight(fwSemibold)
			if len(runs) == 0 {
				mg.Text(c, locales.CrNoRuns()).FontSize(fsSmall).TextColor(p.ink3)
				return
			}
			for _, run := range runs {
				line := run.Summary
				if run.ReportURL != "" {
					line += "\n" + run.ReportURL
				}
				mg.Text(c, line).FontSize(fsSmall).TextColor(p.ink2)
			}
		})
	})
}

func (a *app) saveReview(st *reviewState) {
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	if strings.TrimSpace(st.publicBase) != "" || au.Review.PublicBase() != strings.TrimSpace(st.publicBase) {
		if err := au.Review.SetPublicBase(st.publicBase); err != nil {
			st.note = err.Error()
			return
		}
	}
	d := gitlabhook.Draft{
		BaseURL: st.base, Project: st.project, Token: st.token,
		CodeReview: st.codeReview, AutoTest: st.autoTest, AppID: st.appID, RequiredFlows: st.flows,
	}
	var err error
	if st.editing != "" {
		_, err = au.Review.Update(st.editing, d)
	} else {
		_, err = au.Review.Add(d)
	}
	if err != nil {
		st.note = err.Error()
		return
	}
	st.note = ""
	st.editing = ""
	st.project, st.token, st.appID, st.flows = "", "", "", ""
	st.codeReview, st.autoTest = false, false
}
