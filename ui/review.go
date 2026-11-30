package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/gitlabhook"
)

// reviewState is the Automation CR form. GitLab is the instance; the
// project fields are one project under it.
type reviewState struct {
	base, token, project, appID, flows, publicBase string
	codeReview, autoTest                           bool
	note                                           string
	editing                                        string
	loaded                                         bool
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
			if !st.loaded {
				base, _ := au.Review.GitLab()
				if base == "" {
					base = gitlabhook.DefaultBase
				}
				st.base = base
				st.publicBase = au.Review.PublicBase()
				st.loaded = true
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
				_, hasToken := au.Review.GitLab()
				hint := locales.CrTokenHint()
				if hasToken {
					hint = locales.CrTokenKept()
				}
				settingRow(c, locales.CrToken(), hint, true, func() {
					mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
						mg.TextInput(c.Key("cr-token"), &st.token).Width(220)
						if button(c, locales.CrGitLabSave(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
							a.saveGitLab(st)
						}
					})
				})
			})
			if !au.Review.Ready() {
				mg.Text(c, locales.CrGitLabNeeded()).FontSize(fsSmall).TextColor(p.ink2)
			} else {
				mg.Text(c, locales.CrGitLabReady()).FontSize(fsSmall).TextColor(p.ink3)
				group(c).Children(func() {
					settingRow(c, locales.CrProject(), locales.CrProjectHint(), false, func() {
						mg.TextInput(c.Key("cr-project"), &st.project).Width(280)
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
			}
			list := au.Review.List()
			if len(list) == 0 {
				mg.Text(c, locales.CrEmpty()).FontSize(fsSmall).TextColor(p.ink3)
			}
			for _, proj := range list {
				proj := proj
				group(c).Children(func() {
					settingRow(c, proj.Project, "", false, func() {
						mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
							if button(c, locales.CrEdit(), btnOpt{small: true}).Clicked() {
								st.editing = proj.ID
								st.project = proj.Project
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
					a.reviewDevices(c, au, proj)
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

func (a *app) reviewDevices(c *mg.Context, au *Automation, proj gitlabhook.Project) {
	chosen := map[string]bool{}
	for _, id := range proj.Devices {
		chosen[id] = true
	}
	settingRow(c, locales.CrDevices(), locales.CrDevicesHint(), false, func() {
		mg.Column(c).Gap(6).Children(func() {
			if len(a.devices) == 0 {
				mg.Text(c, locales.CrDevicesNone()).FontSize(fsSmall).TextColor(pal(c).ink3)
			}
			for _, d := range a.devices {
				d := d
				on := chosen[d.Info.ID]
				name := d.Info.Name
				if name == "" {
					name = d.Info.ID
				}
				word := locales.SettingsSkillsOff()
				if on {
					word = locales.SettingsSkillsOn()
				}
				if button(c.Key("dev-"+d.Info.ID), name+" · "+word, btnOpt{small: true}).Clicked() {
					var next []string
					if on {
						for _, id := range proj.Devices {
							if id != d.Info.ID {
								next = append(next, id)
							}
						}
					} else {
						next = append(append([]string{}, proj.Devices...), d.Info.ID)
					}
					if err := au.Review.SetDevices(proj.ID, next); err != nil {
						a.cr.note = err.Error()
					}
				}
			}
			if len(proj.Devices) > 0 && button(c, locales.CrDevicesClear(), btnOpt{small: true}).Clicked() {
				if err := au.Review.SetDevices(proj.ID, nil); err != nil {
					a.cr.note = err.Error()
				}
			}
		})
	})
}

func (a *app) saveGitLab(st *reviewState) {
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	if err := au.Review.SetPublicBase(st.publicBase); err != nil {
		st.note = err.Error()
		return
	}
	if err := au.Review.SetGitLab(st.base, st.token); err != nil {
		st.note = err.Error()
		return
	}
	st.note = ""
	st.token = ""
}

func (a *app) saveReview(st *reviewState) {
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	d := gitlabhook.Draft{
		Project:    st.project,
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
	st.project, st.appID, st.flows = "", "", ""
	st.codeReview, st.autoTest = false, false
}
