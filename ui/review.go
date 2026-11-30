package ui

import (
	"errors"
	"fmt"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/approutes"
	"github.com/DIYgod/pinky/internal/gitlabhook"
)

// reviewState is the Automation CR page. One form is open at a time:
// either a GitLab instance or a project under one instance.
type reviewState struct {
	publicBase                  string
	loaded                      bool
	note                        string
	bad                         bool
	showInst                    bool
	instID, instBase, instToken string
	showProj                    bool
	projID, projInst, project   string
	codeReview, autoTest        bool
	apps, devices               map[string]bool
	flows                       string
}

func (a *app) reviewPage(c *mg.Context) {
	p := pal(c)
	pageHeader(c, func() { pageTitle(c, locales.CrTitle()) })
	mg.Scroll(c).Grow(1).MinHeight(0).Padding(28, 40).Children(func() {
		mg.Column(c).MaxWidth(720).Gap(16).Children(func() {
			mg.Text(c, locales.CrDesc()).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2)
			mg.Text(c, locales.CrSSL()).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink3)
			au := a.opt.Automation
			if au == nil || au.Review == nil {
				mg.Text(c, locales.SettingsAutomationUnavailable()).FontSize(fsSmall).TextColor(p.ink2)
				return
			}
			st := &a.cr
			if !st.loaded {
				st.publicBase = au.Review.PublicBase()
				st.loaded = true
			}
			if st.note != "" {
				color := p.ink2
				if st.bad {
					color = p.red
				}
				mg.Text(c, st.note).FontSize(fsSmall).TextColor(color).Role(mg.RoleStatus)
			}
			addr := a.settings.RemoteAddr
			if addr == "" {
				addr = DefaultRemoteAddr
			}
			hook := gitlabhook.WebhookURL(au.Review.PublicBase(), addr)
			a.copyRow(c, locales.CrWebhook(), hook, hook, locales.CrCopy(), locales.CrCopied(), false)
			group(c).Children(func() {
				settingRow(c, locales.CrPublicBase(), locales.CrPublicBaseDesc(), true, func() {
					mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
						mg.TextInput(c.Key("cr-public"), &st.publicBase).Placeholder(gitlabhook.Origin("", addr)).Width(280)
						if button(c, locales.CrSave(), btnOpt{small: true}).Clicked() {
							a.savePublicBase(c, st)
						}
					})
				})
			})

			instances := au.Review.Instances()
			if len(instances) == 0 && !st.showInst {
				mg.Text(c, locales.CrGitLabNeeded()).FontSize(fsSmall).TextColor(p.ink2)
			}
			for _, g := range instances {
				g := g
				a.reviewInstance(c, au, st, g, hook)
			}
			if st.showInst && st.instID == "" {
				a.reviewInstanceForm(c, st)
			}
			if !st.showInst {
				if button(c, locales.CrInstanceAdd(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
					st.showInst = true
					st.instID, st.instToken = "", ""
					st.instBase = gitlabhook.DefaultBase
					st.showProj = false
					st.bad = false
				}
			}
			a.reviewRuns(c, au, p)
		})
	})
}

func (a *app) reviewInstance(c *mg.Context, au *Automation, st *reviewState, g gitlabhook.Instance, hook string) {
	p := pal(c)
	mg.Column(c).Gap(10).Children(func() {
		mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
			mg.Text(c, g.BaseURL).FontSize(fsHeadline).FontWeight(fwSemibold).Grow(1).MinWidth(0)
			if button(c, locales.CrEdit(), btnOpt{small: true}).Clicked() {
				st.showInst = true
				st.instID, st.instBase, st.instToken = g.ID, g.BaseURL, ""
				st.showProj = false
			}
			if button(c, locales.CrInstanceDelete(), btnOpt{small: true}).Clicked() {
				if err := au.Review.DeleteInstance(g.ID); err != nil {
					msg := err.Error()
					if errors.Is(err, gitlabhook.ErrInstanceHasProjects) {
						msg = locales.CrInstanceBlocked()
					}
					a.reviewNote(c, st, msg, true)
				} else {
					a.reviewNote(c, st, locales.CrInstanceDeleted(), false)
					if st.instID == g.ID {
						st.showInst = false
					}
				}
			}
		})
		if g.Token != "" {
			mg.Text(c, locales.CrTokenKept()).FontSize(fsCaption).TextColor(p.ink3)
		}
		if st.showInst && st.instID == g.ID {
			a.reviewInstanceForm(c, st)
		}
		var mine []gitlabhook.Project
		for _, proj := range au.Review.List() {
			if proj.InstanceID == g.ID {
				mine = append(mine, proj)
			}
		}
		if len(mine) == 0 && !(st.showProj && st.projInst == g.ID) {
			mg.Text(c, locales.CrEmpty()).FontSize(fsSmall).TextColor(p.ink3)
		}
		for _, proj := range mine {
			a.reviewProjectCard(c, au, st, proj, hook)
		}
		if st.showProj && st.projInst == g.ID {
			a.reviewProjectForm(c, au, st)
		} else if button(c, locales.CrAdd(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
			st.showProj = true
			st.projInst = g.ID
			st.projID, st.project, st.flows = "", "", ""
			st.codeReview, st.autoTest = true, false
			st.apps, st.devices = map[string]bool{}, map[string]bool{}
			st.showInst = false
			st.bad = false
		}
	})
}

func (a *app) reviewInstanceForm(c *mg.Context, st *reviewState) {
	group(c).Children(func() {
		settingRow(c, locales.CrBase(), "", false, func() {
			mg.TextInput(c.Key("cr-base-"+st.instID), &st.instBase).Width(280)
		})
		hint := locales.CrTokenHint()
		if st.instID != "" {
			hint = locales.CrTokenKept()
		}
		settingRow(c, locales.CrToken(), hint, true, func() {
			mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
				mg.TextInput(c.Key("cr-token-"+st.instID), &st.instToken).Width(220)
				if button(c, locales.CrGitLabSave(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
					a.saveInstance(c, st)
				}
				if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
					st.showInst = false
				}
			})
		})
	})
}

func (a *app) reviewProjectCard(c *mg.Context, au *Automation, st *reviewState, proj gitlabhook.Project, hook string) {
	group(c).Children(func() {
		settingRow(c, proj.Project, proj.BaseURL, false, func() {
			mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
				if button(c, locales.CrEdit(), btnOpt{small: true}).Clicked() {
					a.editProject(st, proj)
				}
				if button(c, locales.CrRemove(), btnOpt{small: true}).Clicked() {
					if err := au.Review.Remove(proj.ID); err != nil {
						a.reviewNote(c, st, err.Error(), true)
						return
					}
					if st.projID == proj.ID {
						st.showProj = false
						st.projID = ""
					}
					a.reviewNote(c, st, locales.CrProjectDeleted(), false)
				}
			})
		})
		flags := locales.CrCodeReview()
		if proj.CodeReview {
			flags += " · " + locales.SwitchOn()
		} else {
			flags += " · " + locales.SwitchOff()
		}
		flags += " · " + locales.CrAutoTest()
		if proj.AutoTest {
			flags += " · " + locales.SwitchOn()
		} else {
			flags += " · " + locales.SwitchOff()
		}
		if apps := proj.Apps(); len(apps) > 0 {
			flags += " · " + strings.Join(apps, ", ")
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
						a.reviewNote(c, st, err.Error(), true)
					} else {
						a.reviewNote(c, st, locales.CrSecretNew(), false)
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

func (a *app) editProject(st *reviewState, proj gitlabhook.Project) {
	st.showProj = true
	st.showInst = false
	st.projID = proj.ID
	st.projInst = proj.InstanceID
	st.project = proj.Project
	st.codeReview, st.autoTest = proj.CodeReview, proj.AutoTest
	st.flows = proj.RequiredFlows
	st.apps = map[string]bool{}
	for _, id := range proj.Apps() {
		st.apps[id] = true
	}
	st.devices = map[string]bool{}
	for _, id := range proj.Devices {
		st.devices[id] = true
	}
	st.bad = false
}

func (a *app) reviewProjectForm(c *mg.Context, au *Automation, st *reviewState) {
	group(c).Children(func() {
		settingRow(c, locales.CrProject(), locales.CrProjectHint(), false, func() {
			mg.TextInput(c.Key("cr-project"), &st.project).Width(280)
		})
		settingRow(c, locales.CrCodeReview(), "", false, func() {
			onOffButtons(c, "cr-review", st.codeReview, func(on bool) { st.codeReview = on })
		})
		settingRow(c, locales.CrAutoTest(), locales.CrAutoTestDesc(), false, func() {
			onOffButtons(c, "cr-test", st.autoTest, func(on bool) { st.autoTest = on })
		})
		if st.autoTest {
			settingRow(c, locales.CrApp(), "", false, func() {
				a.reviewAppPicks(c, au, st)
			})
			settingRow(c, locales.CrFlows(), locales.CrFlowsHint(), false, func() {
				mg.TextInput(c.Key("cr-flows"), &st.flows).Width(280)
			})
			settingRow(c, locales.CrDevices(), locales.CrDevicesHint(), false, func() {
				a.reviewDevicePicks(c, st)
			})
		}
		settingRow(c, "", "", true, func() {
			label := locales.CrAdd()
			if st.projID != "" {
				label = locales.CrSave()
			}
			mg.Row(c).Gap(8).Children(func() {
				if button(c, label, btnOpt{small: true, kind: btnPrimary}).Clicked() {
					a.saveReview(c, st)
				}
				if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
					st.showProj = false
					st.projID = ""
				}
			})
		})
	})
}

func (a *app) reviewAppPicks(c *mg.Context, au *Automation, st *reviewState) {
	var routes []approutes.App
	if au.Routes != nil {
		routes = au.Routes.List()
	}
	if len(routes) == 0 {
		mg.Text(c, locales.CrAppsEmpty()).FontSize(fsSmall).TextColor(pal(c).ink3)
		return
	}
	if st.apps == nil {
		st.apps = map[string]bool{}
	}
	mg.Column(c).Gap(6).Children(func() {
		for _, app := range routes {
			app := app
			on := st.apps[app.Name]
			opt := btnOpt{small: true}
			if on {
				opt.kind = btnPrimary
			}
			label := app.Name
			if app.AndroidPackage != "" {
				label += " · " + app.AndroidPackage
			} else if app.IOSBundleID != "" {
				label += " · " + app.IOSBundleID
			}
			if button(c.Key("app-"+app.Name), label, opt).Clicked() {
				st.apps[app.Name] = !on
			}
		}
	})
}

func (a *app) reviewDevicePicks(c *mg.Context, st *reviewState) {
	if st.devices == nil {
		st.devices = map[string]bool{}
	}
	if len(a.devices) == 0 {
		mg.Text(c, locales.CrDevicesNone()).FontSize(fsSmall).TextColor(pal(c).ink3)
		return
	}
	mg.Column(c).Gap(6).Children(func() {
		for _, d := range a.devices {
			d := d
			on := st.devices[d.Info.ID]
			name := d.Info.Name
			if name == "" {
				name = d.Info.ID
			}
			onOffButtons(c, "form-dev-"+d.Info.ID, on, func(v bool) { st.devices[d.Info.ID] = v })
			mg.Text(c, name).FontSize(fsCaption).TextColor(pal(c).ink3)
		}
	})
}

func (a *app) reviewRuns(c *mg.Context, au *Automation, p *palette) {
	runs := au.Review.Recent()
	list := au.Review.List()
	mg.Text(c, locales.CrRuns()).FontSize(fsHeadline).FontWeight(fwSemibold)
	if len(runs) == 0 {
		mg.Text(c, locales.CrNoRuns()).FontSize(fsSmall).TextColor(p.ink3)
		return
	}
	for _, run := range runs {
		name, base := run.ProjectID, ""
		for _, proj := range list {
			if proj.ID == run.ProjectID {
				name, base = proj.Project, proj.BaseURL
			}
		}
		line := fmt.Sprintf("%s · %s · !%d\n%s", base, name, run.MRIID, run.Summary)
		if run.ReportURL != "" {
			line += "\n" + run.ReportURL
		}
		mg.Text(c, line).FontSize(fsSmall).TextColor(p.ink2)
	}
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
				onOffButtons(c, "dev-"+proj.ID+"-"+d.Info.ID, on, func(v bool) {
					var next []string
					if v {
						next = append(append([]string{}, proj.Devices...), d.Info.ID)
					} else {
						for _, id := range proj.Devices {
							if id != d.Info.ID {
								next = append(next, id)
							}
						}
					}
					if err := au.Review.SetDevices(proj.ID, next); err != nil {
						a.cr.note, a.cr.bad = err.Error(), true
					}
				})
				mg.Text(c, name).FontSize(fsCaption).TextColor(pal(c).ink3)
			}
		})
	})
}

func (a *app) reviewNote(c *mg.Context, st *reviewState, msg string, bad bool) {
	st.note, st.bad = msg, bad
	c.Toast(msg)
}

func (a *app) savePublicBase(c *mg.Context, st *reviewState) {
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	if err := au.Review.SetPublicBase(st.publicBase); err != nil {
		a.reviewNote(c, st, err.Error(), true)
		return
	}
	a.reviewNote(c, st, locales.CrPublicSaved(), false)
}

func (a *app) saveInstance(c *mg.Context, st *reviewState) {
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	var err error
	if st.instID == "" {
		_, err = au.Review.AddInstance(st.instBase, st.instToken)
	} else {
		err = au.Review.UpdateInstance(st.instID, st.instBase, st.instToken)
	}
	if err != nil {
		a.reviewNote(c, st, err.Error(), true)
		return
	}
	st.instToken = ""
	st.showInst = false
	a.reviewNote(c, st, locales.CrGitLabSaved(), false)
}

func (a *app) saveReview(c *mg.Context, st *reviewState) {
	au := a.opt.Automation
	if au == nil || au.Review == nil {
		return
	}
	var apps []string
	if au.Routes != nil {
		for _, app := range au.Routes.List() {
			if st.apps[app.Name] {
				apps = append(apps, app.Name)
			}
		}
	}
	var devices []string
	for _, d := range a.devices {
		if st.devices[d.Info.ID] {
			devices = append(devices, d.Info.ID)
		}
	}
	d := gitlabhook.Draft{
		InstanceID: st.projInst, Project: st.project,
		CodeReview: st.codeReview, AutoTest: st.autoTest,
		AppIDs: apps, RequiredFlows: st.flows, Devices: devices,
	}
	var err error
	if st.projID != "" {
		_, err = au.Review.Update(st.projID, d)
	} else {
		_, err = au.Review.Add(d)
	}
	if err != nil {
		a.reviewNote(c, st, err.Error(), true)
		if st.projID != "" && au.Review.Project(st.projID).ID == "" {
			st.projID = ""
		}
		return
	}
	st.showProj = false
	st.projID = ""
	a.reviewNote(c, st, locales.CrProjectSaved(), false)
}
