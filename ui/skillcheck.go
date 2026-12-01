package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/skills"
)

// SkillCheck runs readiness checks of enabled skills.
type SkillCheck struct {
	Last             func() skills.CheckReport
	Run              func(ctx context.Context, onItem func(skills.SkillCheckItem)) (skills.CheckReport, error)
	RunOne           func(ctx context.Context, id string) (skills.SkillCheckItem, error)
	SetEnv           func(skillID, name, value string) error
	GlobalEnvNames   func() []string
	GlobalEnvGet     func(name string) string
	GlobalEnvSet     func(name, value string) error
	GlobalEnvDelete  func(name string) error
	HostEnvPresent   func(name string) bool
	ModelConfigured  func() bool
	RepairChat       func(ctx context.Context, history []SkillRepairChatLine) (string, []skills.RepairAction, error)
	ApplyRepair      func(skills.RepairAction) error
	RunPipInstall    func(ctx context.Context, pkg string) error
	PythonHint       func() string
	PipCommand       func(pkg string) string
}

// SkillRepairChatLine is one message in the optional repair assistant.
type SkillRepairChatLine struct {
	Role string
	Text string
}

type skillRepairDraft struct {
	skillID string
	envName string
	value   string
	global  bool
	pipOpen bool
	pipPkg  string
	busy    bool
}

func (a *app) skillCheckResult(sc *SkillCheck, id string) (skills.SkillCheckItem, bool) {
	if id == "" {
		return skills.SkillCheckItem{}, false
	}
	st := &a.auto
	if st.skillItems != nil {
		if it, ok := st.skillItems[id]; ok {
			return it, true
		}
	}
	if sc == nil || sc.Last == nil {
		return skills.SkillCheckItem{}, false
	}
	for _, it := range sc.Last().Items {
		if it.ID == id {
			return it, true
		}
	}
	return skills.SkillCheckItem{}, false
}

func (a *app) skillChecking(id string) bool {
	st := &a.auto
	return st.skillChecking != nil && st.skillChecking[id]
}

func (a *app) skillListRow(c *mg.Context, au *Automation, sk skills.Skill) {
	p := pal(c)
	st := &a.auto
	sc := au.SkillCheck
	groupRow(c, mg.Column(c.Key("skill-"+sk.ID)).Gap(sp2).FillWidth(), true).Children(func() {
		mg.Column(c).FillWidth().Grow(1).MinWidth(0).Gap(2).Children(func() {
			mg.Text(c, sk.Name).FontWeight(fwMedium).LineHeight(1.3)
			if sk.Description != "" {
				mg.Text(c, sk.Description).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2)
			}
			if sc != nil {
				a.skillCheckStatusLine(c, sc, sk.ID)
			}
		})
		mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
			if sc != nil && a.skillChecking(sk.ID) {
				spinner(c).Shrink(0)
			}
			onOffButtons(c, "skill-"+sk.ID, sk.Enabled, func(on bool) {
				_ = au.Skills.SetEnabled(sk.ID, on)
				if on && sc != nil {
					a.scheduleSkillCheck(sc, sk.ID)
				}
			})
			if button(c, locales.SettingsSkillsSync(), btnOpt{small: true}).Clicked() {
				if err := au.Skills.Sync(sk.ID); err != nil {
					st.note = err.Error()
				} else if sc != nil {
					a.scheduleSkillCheck(sc, sk.ID)
				}
			}
			if button(c, locales.SettingsSkillsRemove(), btnOpt{small: true}).Clicked() {
				if err := au.Skills.Remove(sk.ID); err != nil {
					st.note = err.Error()
				}
			}
		})
	})
	if sc != nil {
		a.skillCheckFixPanel(c, sc, sk.ID)
	}
}

func (a *app) skillCheckStatusLine(c *mg.Context, sc *SkillCheck, id string) {
	if a.skillChecking(id) {
		return
	}
	it, ok := a.skillCheckResult(sc, id)
	if !ok {
		return
	}
	status := skills.NormalizeCheckStatus(it.Status)
	if status == skills.CheckReady {
		return
	}
	p := pal(c)
	st := &a.auto
	color, icon, label := p.amber, icAlert, locales.SettingsSkillsSelfCheckBlocked()
	if status == skills.CheckFailed {
		color, icon, label = p.red, icX, locales.SettingsSkillsSelfCheckFailed()
	}
	expanded := st.skillExpand != nil && st.skillExpand[id]
	mg.Row(c).Gap(6).AlignItems(mg.Center).FillWidth().Children(func() {
		mg.Icon(c, icon).FontSize(iconSmall).TextColor(color).Shrink(0)
		mg.Text(c, label).FontSize(fsCaption).TextColor(color).LineHeight(1.4).Grow(1).MinWidth(0)
		if len(it.Blockers) > 0 && !expanded {
			if button(c.Key("skill-fix-open-"+id), locales.SettingsSkillsSelfCheckShowFixes(), btnOpt{small: true}).Shrink(0).Clicked() {
				if st.skillExpand == nil {
					st.skillExpand = map[string]bool{}
				}
				st.skillExpand[id] = true
			}
		}
	})
}

func (a *app) skillCheckFixPanel(c *mg.Context, sc *SkillCheck, id string) {
	p := pal(c)
	st := &a.auto
	if st.skillExpand == nil || !st.skillExpand[id] {
		return
	}
	it, ok := a.skillCheckResult(sc, id)
	if !ok {
		return
	}
	status := skills.NormalizeCheckStatus(it.Status)
	if status == skills.CheckReady {
		return
	}
	mg.Column(c.Key("skill-fix-"+id)).Gap(sp2).Padding(0, sp3, sp2, sp3).FillWidth().Children(func() {
		mg.Row(c).Gap(8).AlignItems(mg.Center).Wrap().Children(func() {
			if button(c.Key("skill-fix-hide-"+id), locales.SettingsSkillsSelfCheckHideFixes(), btnOpt{small: true}).Clicked() {
				st.skillExpand[id] = false
			}
			if sc.RunOne != nil {
				if button(c.Key("recheck-"+id), locales.SettingsSkillsSelfCheckRecheck(), btnOpt{small: true}).Clicked() {
					a.scheduleSkillCheck(sc, id)
				}
			}
		})
		if it.Summary != "" {
			mg.Text(c, it.Summary).FontSize(fsCaption).TextColor(p.ink2).LineHeight(1.4).Selectable()
		}
		for _, b := range it.Blockers {
			b := b
			a.skillBlockerRow(c.Key("blk-"+id+"-"+b.Name), sc, id, b)
		}
		if hasEnvFix(it.Blockers) {
			a.skillGlobalEnvInline(c, sc)
		}
	})
	a.skillRepairDialogs(c, sc)
}

func hasEnvFix(blockers []skills.CheckBlocker) bool {
	for _, b := range blockers {
		if b.Fix == skills.FixSetEnv {
			return true
		}
	}
	return false
}

func (a *app) skillBlockerRow(c *mg.Context, sc *SkillCheck, skillID string, b skills.CheckBlocker) {
	p := pal(c)
	st := &a.auto
	if st.skillRepair == nil {
		st.skillRepair = &skillRepairDraft{}
	}
	d := st.skillRepair
	mg.Column(c).Gap(sp1).Padding(sp1, 0, 0, 0).FillWidth().Children(func() {
		mg.Row(c).Gap(8).AlignItems(mg.Start).FillWidth().Children(func() {
			mg.Text(c, b.Name).FontSize(fsSmall).FontWeight(fwSemibold).LineHeight(1.3).Shrink(0)
			mg.Text(c, b.Detail).FontSize(fsCaption).TextColor(p.ink2).LineHeight(1.4).Grow(1).MinWidth(0)
		})
		mg.Row(c).Gap(8).AlignItems(mg.Center).Wrap().Children(func() {
			switch b.Fix {
			case skills.FixSetEnv:
				if sc.HostEnvPresent != nil && sc.HostEnvPresent(b.Name) {
					if button(c.Key("fix-adopt-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckAdoptEnv(), btnOpt{small: true}).Shrink(0).Clicked() && sc.ApplyRepair != nil {
						if err := sc.ApplyRepair(skills.RepairAction{Type: skills.RepairAdoptHostEnv, Name: b.Name}); err != nil {
							st.skillCheckNote = err.Error()
						} else {
							a.scheduleSkillCheck(sc, skillID)
						}
					}
				}
				if button(c.Key("fix-env-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckSetEnv(), btnOpt{small: true, kind: btnPrimary}).Shrink(0).Clicked() {
					d.skillID, d.envName, d.value, d.global = skillID, b.Name, "", false
				}
				if sc.GlobalEnvSet != nil {
					if button(c.Key("fix-genv-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckSetGlobalEnv(), btnOpt{small: true}).Shrink(0).Clicked() {
						d.skillID, d.envName, d.value, d.global = skillID, b.Name, "", true
					}
				}
			case skills.FixRunInstall:
				if button(c.Key("fix-pip-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckInstall(), btnOpt{small: true, kind: btnPrimary}).Shrink(0).Clicked() {
					d.pipOpen, d.pipPkg, d.skillID = true, b.Name, skillID
				}
			case skills.FixCopyInstall:
				hint := skills.PythonInstallHint()
				if b.Kind == "bin" && b.Name == "node" {
					hint = locales.SettingsSkillsSelfCheckNodeHint()
				} else if sc.PythonHint != nil && (b.Kind == "python" || b.Name == "python3") {
					hint = sc.PythonHint()
				}
				if button(c.Key("fix-copy-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckCopyStep(), btnOpt{small: true}).Shrink(0).Clicked() {
					a.copy(c, hint, locales.SettingsSkillsSelfCheckCopied())
				}
				if b.Kind == "pip" && sc.PipCommand != nil {
					if button(c.Key("fix-pip-cmd-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckCopyCmd(), btnOpt{small: true}).Shrink(0).Clicked() {
						a.copy(c, sc.PipCommand(b.Name), locales.SettingsSkillsSelfCheckCopied())
					}
				}
			}
		})
		envOpen := d.envName == b.Name && (d.global || d.skillID == skillID)
		if b.Fix == skills.FixSetEnv && envOpen {
			mg.Column(c).Gap(6).FillWidth().Children(func() {
				mg.TextInput(c.Key("env-v-"+b.Name), &d.value).Placeholder(b.Name).Password().FillWidth()
				mg.Row(c).Gap(6).Children(func() {
					save := locales.SettingsSkillsSelfCheckSave()
					if d.global {
						save = locales.SettingsSkillsGlobalEnvSave()
					}
					if button(c, save, btnOpt{small: true, kind: btnPrimary}).Clicked() {
						if d.global {
							if sc.GlobalEnvSet != nil {
								if err := sc.GlobalEnvSet(b.Name, d.value); err != nil {
									st.skillCheckNote = err.Error()
								} else {
									d.skillID, d.envName, d.value, d.global = "", "", "", false
									a.scheduleSkillCheck(sc, skillID)
								}
							}
						} else if sc.SetEnv != nil {
							if err := sc.SetEnv(skillID, b.Name, d.value); err != nil {
								st.skillCheckNote = err.Error()
							} else {
								d.skillID, d.envName, d.value, d.global = "", "", "", false
								a.scheduleSkillCheck(sc, skillID)
							}
						}
					}
				})
			})
		}
	})
	_ = p
}

func (a *app) skillRepairDialogs(c *mg.Context, sc *SkillCheck) {
	st := &a.auto
	d := st.skillRepair
	if d == nil || !d.pipOpen || sc.RunPipInstall == nil {
		return
	}
	msg := locales.SettingsSkillsSelfCheckPipConfirm(d.pipPkg)
	if sc.PipCommand != nil {
		if cmd := sc.PipCommand(d.pipPkg); cmd != "" {
			msg = msg + "\n\n" + cmd
		}
	}
	if mg.AlertDialog(c.Key("skill-pip-dialog"), &d.pipOpen, locales.SettingsSkillsSelfCheckInstall(), msg,
		locales.ActivityDeleteCancel(), locales.SettingsSkillsSelfCheckInstall()) == 1 {
		d.busy = true
		id, pkg := d.skillID, d.pipPkg
		go func() {
			ctx := a.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			err := sc.RunPipInstall(ctx, pkg)
			a.post(func() {
				d.busy = false
				d.pipOpen, d.pipPkg = false, ""
				if err != nil {
					st.skillCheckNote = err.Error()
					return
				}
				a.scheduleSkillCheck(sc, id)
			})
		}()
	}
}

func (a *app) scheduleSkillCheck(sc *SkillCheck, id string) {
	if sc == nil || sc.RunOne == nil {
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	st := &a.auto
	if st.skillChecking == nil {
		st.skillChecking = map[string]bool{}
	}
	if st.skillChecking[id] {
		return
	}
	st.skillChecking[id] = true
	go func() {
		ctx := a.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		item, err := sc.RunOne(ctx, id)
		a.post(func() {
			delete(st.skillChecking, id)
			if err != nil {
				st.skillCheckNote = skillCheckErrText(err)
				return
			}
			if st.skillItems == nil {
				st.skillItems = map[string]skills.SkillCheckItem{}
			}
			st.skillItems[id] = item
			st.skillCheckNote = ""
			status := skills.NormalizeCheckStatus(item.Status)
			if status != skills.CheckReady && len(item.Blockers) > 0 {
				if st.skillExpand == nil {
					st.skillExpand = map[string]bool{}
				}
				st.skillExpand[id] = true
			}
		})
	}()
}

func (a *app) scheduleAllSkillChecks(sc *SkillCheck) {
	au := a.opt.Automation
	if au == nil || au.Skills == nil {
		return
	}
	for _, sk := range au.Skills.List() {
		a.scheduleSkillCheck(sc, sk.ID)
	}
}

func skillCheckErrText(err error) string {
	if errors.Is(err, skills.ErrNoEnabledSkills) {
		return locales.SettingsSkillsSelfCheckNoneEnabled()
	}
	if errors.Is(err, skills.ErrCheckBusy) {
		return locales.SettingsSkillsSelfCheckBusy()
	}
	return fmt.Sprintf("%v", err)
}