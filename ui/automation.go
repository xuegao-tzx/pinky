package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/approutes"
	"github.com/DIYgod/pinky/internal/deskweb"
	"github.com/DIYgod/pinky/internal/gitlabhook"
	"github.com/DIYgod/pinky/internal/skills"
)

// Automation is the skills library, app routes and embedded browser the
// window shows and the model drives.
type Automation struct {
	Skills     *skills.Library
	Routes     *approutes.Catalog
	Web        *deskweb.Session
	Review     *gitlabhook.Projects
	SkillCheck *SkillCheck
}

// automationState is what the person is typing in Settings › Automation
// and in the browser page.
type automationState struct {
	picking                           bool
	routeName, routeScheme            string
	routeAndroid, routeIOS, routePath string
	webURL                            string
	note                              string
	busy                              bool
	proto                             map[string]*protoDraft
	skillCheckNote                    string
	skillCheckSeq                     int
	skillChecking                     map[string]bool
	skillItems                        map[string]skills.SkillCheckItem
	skillExpand                       map[string]bool
	skillRepair                       *skillRepairDraft
	skillGlobal                       *skillGlobalDraft
}

type skillGlobalDraft struct {
	name  string
	value string
}

type protoDraft struct {
	name, path string
	editing    string // the link being edited; empty adds a new one
}

func (st *automationState) draft(app string) *protoDraft {
	if st.proto == nil {
		st.proto = map[string]*protoDraft{}
	}
	d := st.proto[app]
	if d == nil {
		d = &protoDraft{}
		st.proto[app] = d
	}
	return d
}

// onOffButtons is a pair of explicit actions. The side that matches on
// is drawn as the primary button. Clicking that side does nothing.
func onOffButtons(c *mg.Context, key string, on bool, set func(bool)) {
	onOpt, offOpt := btnOpt{small: true}, btnOpt{small: true}
	if on {
		onOpt.kind = btnPrimary
	} else {
		offOpt.kind = btnPrimary
	}
	mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
		if button(c.Key(key+"-on"), locales.SwitchOn(), onOpt).Clicked() && !on {
			set(true)
		}
		if button(c.Key(key+"-off"), locales.SwitchOff(), offOpt).Clicked() && on {
			set(false)
		}
	})
}

func (a *app) settingsAutomation(c *mg.Context) {
	p := pal(c)
	settingsTitle(c, locales.SettingsAutomationTitle(), locales.SettingsAutomationDesc())
	au := a.opt.Automation
	if au == nil {
		mg.Text(c, locales.SettingsAutomationUnavailable()).FontSize(fsSmall).TextColor(p.ink2)
		return
	}
	st := &a.auto
	if st.note != "" {
		mg.Text(c, st.note).FontSize(fsSmall).TextColor(p.ink2)
	}
	if st.skillCheckNote != "" {
		mg.Text(c, st.skillCheckNote).FontSize(fsSmall).TextColor(p.red).LineHeight(1.4)
	}
	mg.Column(c).Gap(10).Children(func() {
		settingsHeading(c, locales.SettingsSkillsHeading(), locales.SettingsSkillsDesc())
		group(c).Children(func() {
			settingRow(c, locales.SettingsSkillsHeading(), "", true, func() {
				mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
					if button(c, locales.SettingsSkillsChoose(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
						a.chooseSkillFolder()
					}
					if button(c, locales.SettingsSkillsRefresh(), btnOpt{small: true}).Clicked() && au.Skills != nil {
						_ = au.Skills.Reload()
						st.note = ""
						if au.SkillCheck != nil {
							a.scheduleAllSkillChecks(au.SkillCheck)
						}
					}
				})
			})
		})
		if au.Skills != nil {
			for _, problem := range au.Skills.Problems() {
				mg.Text(c, problem).FontSize(fsSmall).TextColor(p.red)
			}
		}
		if au.Skills == nil || len(au.Skills.List()) == 0 {
			mg.Text(c, locales.SettingsSkillsEmpty()).FontSize(fsSmall).TextColor(p.ink3)
		} else {
			for _, sk := range au.Skills.List() {
				sk := sk
				group(c).Children(func() {
					settingRow(c, sk.Name, sk.Description, true, func() {
						mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
							if au.SkillCheck != nil {
								a.skillCheckStatus(c, au.SkillCheck, sk.ID)
							}
							onOffButtons(c, "skill-"+sk.ID, sk.Enabled, func(on bool) {
								_ = au.Skills.SetEnabled(sk.ID, on)
								if on && au.SkillCheck != nil {
									a.scheduleSkillCheck(au.SkillCheck, sk.ID)
								}
							})
							if button(c, locales.SettingsSkillsSync(), btnOpt{small: true}).Clicked() {
								if err := au.Skills.Sync(sk.ID); err != nil {
									st.note = err.Error()
								} else if au.SkillCheck != nil {
									a.scheduleSkillCheck(au.SkillCheck, sk.ID)
								}
							}
							if button(c, locales.SettingsSkillsRemove(), btnOpt{small: true}).Clicked() {
								if err := au.Skills.Remove(sk.ID); err != nil {
									st.note = err.Error()
								}
							}
						})
					})
					if au.SkillCheck != nil {
						a.skillCheckFixPanel(c, au.SkillCheck, sk.ID)
					}
				})
			}
		}
	})
	mg.Column(c).Gap(10).Children(func() {
		settingsHeading(c, locales.SettingsRoutesHeading(), locales.SettingsRoutesDesc())
		group(c).Children(func() {
			settingRow(c, locales.SettingsRoutesName(), "", false, func() {
				mg.TextInput(c.Key("route-name"), &st.routeName).Width(180)
			})
			settingRow(c, locales.SettingsRoutesScheme(), "", false, func() {
				mg.TextInput(c.Key("route-scheme"), &st.routeScheme).Placeholder("hellobike://hellobike.com/").Width(260)
			})
			settingRow(c, locales.SettingsRoutesAndroid(), "", false, func() {
				mg.TextInput(c.Key("route-android"), &st.routeAndroid).Placeholder("com.example.app").Width(220)
			})
			settingRow(c, locales.SettingsRoutesIOS(), "", true, func() {
				mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
					mg.TextInput(c.Key("route-ios"), &st.routeIOS).Placeholder("com.example.app").Width(180)
					if button(c, locales.SettingsRoutesAdd(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
						a.addRoute(st)
					}
				})
			})
		})
		if au.Routes == nil || len(au.Routes.List()) == 0 {
			mg.Text(c, locales.SettingsRoutesEmpty()).FontSize(fsSmall).TextColor(p.ink3)
		} else {
			for _, app := range au.Routes.List() {
				app := app
				line := app.Scheme
				if app.AndroidPackage != "" {
					if line != "" {
						line += "  "
					}
					line += app.AndroidPackage
				}
				if app.IOSBundleID != "" {
					if line != "" {
						line += "  "
					}
					line += app.IOSBundleID
				}
				group(c).Children(func() {
					settingRow(c, app.Name, line, false, func() {
						if button(c, locales.SettingsRoutesRemove(), btnOpt{small: true}).Clicked() {
							_ = au.Routes.Remove(app.Name)
						}
					})
					d := st.draft(app.Name)
					for _, rt := range app.Routes {
						rt := rt
						if d.editing == rt.Name {
							a.protocolFields(c, app.Name, d, true)
							continue
						}
						settingRow(c, rt.Name, rt.Path, false, func() {
							mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
								if button(c, locales.SettingsRoutesProtocolEdit(), btnOpt{small: true}).Clicked() {
									d.editing, d.name, d.path = rt.Name, rt.Name, rt.Path
								}
								if button(c, locales.SettingsRoutesProtocolDelete(), btnOpt{small: true}).Clicked() {
									if err := au.Routes.DeleteProtocol(app.Name, rt.Name); err != nil {
										st.note = err.Error()
									}
								}
							})
						})
					}
					if d.editing == "" {
						a.protocolFields(c, app.Name, d, false)
					}
				})
			}
		}
	})
	on := !a.settings.RemoteOpen
	if a.toggleRowFor(c, "remote-auth", locales.RemoteAuthToggle(), locales.RemoteAuthDesc(), true, &on) {
		a.settings.RemoteOpen = !on
		a.changed()
	}
}

// chooseSkillFolder asks for a skill folder off the main thread. The
// system's folder picker blocks until it closes.
func (a *app) chooseSkillFolder() {
	if a.auto.picking {
		return
	}
	a.auto.picking = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.SettingsSkillsChoose(), Directory: true})
		a.post(func() {
			a.auto.picking = false
			if err != nil {
				a.auto.note = err.Error()
				return
			}
			if len(paths) == 0 {
				return
			}
			a.importSkillPath(paths[0])
		})
	}()
}

func (a *app) importSkillPath(path string) {
	au := a.opt.Automation
	if au == nil || au.Skills == nil {
		return
	}
	path = strings.TrimSpace(path)
	before := map[string]bool{}
	for _, sk := range au.Skills.List() {
		before[sk.ID] = true
	}
	if err := au.Skills.Import(path); err != nil {
		a.auto.note = err.Error()
		return
	}
	a.auto.note = ""
	if au.SkillCheck != nil {
		for _, sk := range au.Skills.List() {
			if !before[sk.ID] || skillSourceUnder(sk.Source, path) {
				a.scheduleSkillCheck(au.SkillCheck, sk.ID)
			}
		}
	}
}

func skillSourceUnder(source, path string) bool {
	source, path = strings.TrimSpace(source), strings.TrimSpace(path)
	if source == "" || path == "" {
		return false
	}
	if source == path {
		return true
	}
	return strings.HasPrefix(source, path+string(os.PathSeparator))
}

func (a *app) addRoute(st *automationState) {
	au := a.opt.Automation
	if au == nil || au.Routes == nil {
		return
	}
	err := au.Routes.Add(approutes.App{
		Name: st.routeName, Scheme: st.routeScheme,
		AndroidPackage: st.routeAndroid, IOSBundleID: st.routeIOS,
	})
	if err != nil {
		st.note = err.Error()
		return
	}
	st.note = ""
	st.routeName, st.routeScheme, st.routeAndroid, st.routeIOS = "", "", "", ""
}

// protocolFields edits one link, or adds one, under an app that already exists.
func (a *app) protocolFields(c *mg.Context, appName string, d *protoDraft, editing bool) {
	au := a.opt.Automation
	key := "proto-" + appName
	if editing {
		key += "-edit"
	}
	label := locales.SettingsRoutesProtocolAdd()
	if editing {
		label = locales.SettingsSave()
	}
	settingRow(c, locales.SettingsRoutesProtocols(), "", true, func() {
		mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
			mg.TextInput(c.Key(key+"-name"), &d.name).Placeholder(locales.SettingsRoutesProtocolName()).Width(100)
			mg.TextInput(c.Key(key+"-path"), &d.path).Placeholder(locales.SettingsRoutesProtocolPath()).Width(180)
			if button(c, label, btnOpt{small: true, kind: btnPrimary}).Clicked() {
				route := approutes.Route{Name: d.name, Path: d.path}
				var err error
				if editing {
					err = au.Routes.UpdateProtocol(appName, d.editing, route)
				} else {
					err = au.Routes.AddProtocol(appName, route)
				}
				if err != nil {
					a.auto.note = err.Error()
					return
				}
				a.auto.note = ""
				d.name, d.path, d.editing = "", "", ""
			}
			if editing && button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
				d.name, d.path, d.editing = "", "", ""
			}
		})
	})
}

func (a *app) ensureBrowser() {
	if a.browser != nil || a.browserErr != nil || a.main == nil {
		return
	}
	h, err := newBrowserHost(a.main)
	if err != nil {
		a.browserErr = err
		if a.opt.Automation != nil && a.opt.Automation.Web != nil {
			a.opt.Automation.Web.FailEngine(err)
		}
		return
	}
	h.poke = func() {
		if a.main != nil {
			a.main.Invalidate()
		}
	}
	h.ui = a.onUI
	h.show = a.presentBrowser
	a.browser = h
	if a.opt.Automation != nil && a.opt.Automation.Web != nil {
		a.opt.Automation.Web.UseEngine(h)
	}
}

// onUI runs fn on the window's thread and waits. WebKit is not safe to
// call from the goroutine that loads a page.
func (a *app) onUI(ctx context.Context, fn func()) error {
	done := make(chan struct{})
	a.post(func() {
		fn()
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// presentBrowser shows the Browser page so its web view is given a size.
func (a *app) presentBrowser(ctx context.Context) error {
	done := make(chan struct{})
	a.post(func() {
		a.page = pageBrowser
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// standbyOrigin is where the off-screen web view sits. MyGo only gives a
// web view a frame when its box meets the window, so one pixel stays
// inside; the other 1280×800 is off-screen and cannot take a click.
func standbyOrigin() (left, top float32) {
	return 1 - browserViewportW, 1 - browserViewportH
}

// standbyBrowser keeps the active web view at 1280×800 while another page
// is showing, without covering that page.
func (a *app) standbyBrowser(c *mg.Context) {
	if a.browser == nil || a.page == pageBrowser {
		return
	}
	view, _ := a.browser.views()
	if view == nil {
		return
	}
	left, top := standbyOrigin()
	mg.WebView(c, view).Absolute().Left(left).Top(top).Width(browserViewportW).Height(browserViewportH).Opacity(0).PassThrough()
}

func (a *app) browserPage(c *mg.Context) {
	p := pal(c)
	pageHeader(c, func() { pageTitle(c, locales.BrowserTitle()) })
	a.ensureBrowser()
	host := a.browser
	st := &a.auto
	mg.Column(c).Grow(1).MinHeight(0).Padding(12, 16).Gap(8).Children(func() {
		mg.Text(c, locales.BrowserEmbedded()).FontSize(fsSmall).TextColor(p.ink2)
		if host == nil {
			if a.browserErr != nil {
				mg.Text(c, a.browserErr.Error()).FontSize(fsSmall).TextColor(p.red)
			} else {
				mg.Text(c, locales.BrowserNoWindow()).FontSize(fsSmall).TextColor(p.ink2)
			}
			return
		}
		view, tabs := host.views()
		mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
			for _, tb := range tabs {
				tb := tb
				label := shownURL(tb.Title)
				if label == "" {
					label = shownURL(tb.URL)
				}
				if label == "" {
					label = locales.BrowserNewTab()
				}
				opt := btnOpt{small: true}
				if tb.Active {
					opt.kind = btnPrimary
				}
				if button(c.Key("tab-"+tb.ID), label, opt).Clicked() {
					_ = host.SwitchTab(context.Background(), tb.ID)
					st.webURL = shownURL(tb.URL)
				}
			}
			if button(c, locales.BrowserNewTab(), btnOpt{small: true}).Clicked() {
				if tab, err := host.NewTab(context.Background(), ""); err != nil {
					st.note = err.Error()
				} else {
					st.webURL = shownURL(tab.URL)
				}
			}
			if button(c, locales.BrowserCloseTab(), btnOpt{small: true}).Clicked() {
				if err := host.CloseTab(context.Background(), ""); err != nil {
					st.note = err.Error()
				}
			}
		})
		mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
			in := mg.TextInput(c.Key("web-url"), &st.webURL).Label(locales.BrowserURL()).Placeholder("https://").Grow(1)
			if button(c, locales.BrowserGo(), btnOpt{kind: btnPrimary}).Clicked() || in.Submitted() {
				a.browse(st.webURL, func(ctx context.Context, url string) (deskweb.Page, error) {
					return host.Navigate(ctx, "", url)
				})
			}
			if button(c, locales.BrowserBack(), btnOpt{}).Clicked() {
				a.browse("", func(ctx context.Context, _ string) (deskweb.Page, error) { return host.Back(ctx, "") })
			}
			if button(c, locales.BrowserForward(), btnOpt{}).Clicked() {
				a.browse("", func(ctx context.Context, _ string) (deskweb.Page, error) { return host.Forward(ctx, "") })
			}
			if button(c, locales.BrowserReload(), btnOpt{}).Clicked() {
				a.browse("", func(ctx context.Context, _ string) (deskweb.Page, error) { return host.Reload(ctx, "") })
			}
			if au := a.opt.Automation; au != nil && au.Web != nil && button(c, locales.BrowserSave(), btnOpt{}).Clicked() {
				if err := au.Web.SaveBookmark("", st.webURL); err != nil {
					st.note = err.Error()
				}
			}
		})
		if au := a.opt.Automation; au != nil && au.Web != nil {
			if marks := au.Web.Bookmarks(); len(marks) > 0 {
				mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
					mg.Text(c, locales.BrowserSaved()).FontSize(fsSmall).TextColor(p.ink2)
					for i, b := range marks {
						b := b
						if blankURL(b.URL) {
							continue
						}
						label := b.Title
						if label == "" || blankURL(label) {
							label = b.URL
						}
						mg.Row(c).Gap(4).AlignItems(mg.Center).Children(func() {
							if button(c.Key(fmt.Sprintf("mark-%d", i)), label, btnOpt{small: true}).Clicked() {
								st.webURL = b.URL
								a.browse(b.URL, func(ctx context.Context, url string) (deskweb.Page, error) {
									return host.Navigate(ctx, "", url)
								})
							}
							if button(c.Key(fmt.Sprintf("mark-del-%d", i)), locales.BrowserRemove(), btnOpt{small: true}).Clicked() {
								if err := au.Web.DeleteBookmark(b.URL); err != nil {
									st.note = err.Error()
								}
							}
						})
					}
				})
			}
		}
		if st.note != "" {
			mg.Text(c, st.note).FontSize(fsSmall).TextColor(p.ink2)
		}
		if view != nil {
			mg.WebView(c, view).Grow(1).MinHeight(240).Radius(8)
		}
	})
}

func (a *app) browse(url string, fn func(context.Context, string) (deskweb.Page, error)) {
	st := &a.auto
	if st.busy {
		return
	}
	st.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		page, err := fn(ctx, url)
		a.post(func() {
			st.busy = false
			if err != nil {
				st.note = err.Error()
				return
			}
			if blankURL(page.URL) {
				st.note = "The page stayed on about:blank."
				return
			}
			st.note = ""
			st.webURL = page.URL
		})
	}()
}
