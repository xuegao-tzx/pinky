package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/skills"
)

// SkillCheck runs readiness checks of enabled skills.
type SkillCheck struct {
	Last          func() skills.CheckReport
	Run           func(ctx context.Context, onItem func(skills.SkillCheckItem)) (skills.CheckReport, error)
	RunOne        func(ctx context.Context, id string) (skills.SkillCheckItem, error)
	SetEnv        func(skillID, name, value string) error
	RunPipInstall func(ctx context.Context, pkg string) error
	PythonHint    func() string
	PipCommand    func(pkg string) string
}

type skillRepairDraft struct {
	skillID string
	envName string
	value   string
	pipOpen bool
	pipPkg  string
	busy    bool
}

func (a *app) settingsSkillCheck(c *mg.Context, au *Automation) {
	p := pal(c)
	st := &a.auto
	sc := au.SkillCheck
	if sc == nil {
		return
	}
	mg.Text(c, locales.SettingsSkillsSelfCheckDesc()).FontSize(fsCaption).TextColor(p.ink3).Margin(0, 0, sp2, 0)
	mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
		opt := btnOpt{small: true, kind: btnDefault}
		if !st.skillCheckBusy {
			opt.kind = btnPrimary
		}
		label := locales.SettingsSkillsSelfCheck()
		if st.skillCheckBusy {
			label = locales.SettingsSkillsSelfChecking()
		}
		if button(c.Key("skill-self-check"), label, opt).Clicked() && !st.skillCheckBusy {
			a.startSkillCheck(sc)
		}
		if st.skillCheckBusy {
			spinner(c)
		}
	})
	if st.skillCheckNote != "" {
		mg.Text(c, st.skillCheckNote).FontSize(fsSmall).TextColor(p.red)
	}
	showingLive := st.skillCheckBusy && len(st.skillCheckLive.Items) > 0
	rep := skills.CheckReport{}
	if !st.skillCheckBusy || showingLive {
		rep = sc.Last()
		if showingLive {
			rep = st.skillCheckLive
		}
	}
	if st.skillCheckBusy && !showingLive {
		mg.Text(c, locales.SettingsSkillsSelfCheckRunning()).FontSize(fsSmall).TextColor(p.ink2).Margin(sp2, 0, 0, 0)
		return
	}
	if len(rep.Items) == 0 && !st.skillCheckBusy {
		mg.Text(c, locales.SettingsSkillsSelfCheckEmpty()).FontSize(fsSmall).TextColor(p.ink3).Margin(sp2, 0, 0, 0)
		return
	}
	if len(rep.Items) == 0 {
		return
	}
	when := ""
	if !rep.At.IsZero() {
		when = rep.At.Local().Format(time.RFC3339)
	}
	if when != "" && !st.skillCheckBusy {
		mg.Text(c, locales.SettingsSkillsSelfCheckAt(when)).FontSize(fsCaption).TextColor(p.ink3)
	}
	if rep.Summary != "" && !st.skillCheckBusy {
		mg.Text(c, rep.Summary).FontSize(fsSmall).TextColor(p.ink2)
	}
	if rep.Model == "skipped" && !st.skillCheckBusy {
		mg.Text(c, locales.SettingsSkillsSelfCheckModelSkipped()).FontSize(fsCaption).TextColor(p.ink3)
	}
	mg.Column(c).Gap(sp2).Margin(sp2, 0, 0, 0).Children(func() {
		for _, it := range rep.Items {
			it := it
			a.skillCheckCard(c.Key("skill-chk-"+it.ID), sc, it)
		}
	})
	a.skillRepairDialogs(c, sc)
}

func (a *app) skillCheckCard(c *mg.Context, sc *SkillCheck, it skills.SkillCheckItem) {
	p := pal(c)
	st := &a.auto
	status := skills.NormalizeCheckStatus(it.Status)
	color := p.green
	icon := icCheck
	label := locales.SettingsSkillsSelfCheckReady()
	switch status {
	case skills.CheckFailed:
		color, icon, label = p.red, icX, locales.SettingsSkillsSelfCheckFailed()
	case skills.CheckBlocked:
		color, icon, label = p.amber, icAlert, locales.SettingsSkillsSelfCheckBlocked()
	}
	mg.Column(c).Padding(sp2, sp3).Gap(sp1).Radius(rControl).Border(1, p.line).Background(p.bg).Children(func() {
		mg.Row(c).Gap(8).AlignItems(mg.Start).Children(func() {
			mg.Icon(c, icon).FontSize(iconSmall).TextColor(color).Margin(2, 0, 0, 0)
			mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				mg.Text(c, it.Name).FontSize(fsBody).FontWeight(fwSemibold)
				mg.Text(c, label).FontSize(fsCaption).TextColor(color)
				if it.Summary != "" {
					mg.Text(c, it.Summary).FontSize(fsCaption).TextColor(p.ink3).Selectable()
				}
				if it.Notes != "" {
					mg.Text(c, it.Notes).FontSize(fsCaption).TextColor(p.ink3)
				}
			})
			if status != skills.CheckReady && sc.RunOne != nil && !st.skillCheckBusy {
				if button(c.Key("recheck-"+it.ID), locales.SettingsSkillsSelfCheckRecheck(), btnOpt{small: true}).Clicked() {
					a.recheckSkill(sc, it.ID)
				}
			}
		})
		for _, b := range it.Blockers {
			b := b
			a.skillBlockerRow(c, sc, it.ID, b)
		}
	})
}

func (a *app) skillBlockerRow(c *mg.Context, sc *SkillCheck, skillID string, b skills.CheckBlocker) {
	p := pal(c)
	st := &a.auto
	if st.skillRepair == nil {
		st.skillRepair = &skillRepairDraft{}
	}
	d := st.skillRepair
	mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
		mg.Text(c, b.Name).FontSize(fsSmall).FontWeight(fwSemibold).Basis(120)
		mg.Text(c, b.Detail).FontSize(fsCaption).TextColor(p.ink2).Grow(1).MinWidth(0)
		switch b.Fix {
		case skills.FixSetEnv:
			if button(c.Key("fix-env-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckSetEnv(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				d.skillID, d.envName, d.value = skillID, b.Name, ""
			}
			if d.skillID == skillID && d.envName == b.Name {
				mg.Row(c.Key("env-in-"+b.Name)).Gap(6).Margin(4, 0, 0, 0).Children(func() {
					mg.TextInput(c.Key("env-v-"+b.Name), &d.value).Placeholder(b.Name).Password().Grow(1)
					if button(c, locales.SettingsSkillsSelfCheckSave(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
						if sc.SetEnv != nil {
							if err := sc.SetEnv(skillID, b.Name, d.value); err != nil {
								st.skillCheckNote = err.Error()
							} else {
								d.skillID, d.envName = "", ""
								a.recheckSkill(sc, skillID)
							}
						}
					}
				})
			}
		case skills.FixRunInstall:
			if button(c.Key("fix-pip-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckInstall(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				d.pipOpen, d.pipPkg, d.skillID = true, b.Name, skillID
			}
		case skills.FixCopyInstall:
			hint := skills.PythonInstallHint()
			if sc.PythonHint != nil {
				hint = sc.PythonHint()
			}
			if button(c.Key("fix-copy-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckCopyStep(), btnOpt{small: true}).Clicked() {
				a.copy(c, hint, locales.SettingsSkillsSelfCheckCopied())
			} else if b.Kind == "pip" && sc.PipCommand != nil {
				if button(c.Key("fix-pip-cmd-"+skillID+"-"+b.Name), locales.SettingsSkillsSelfCheckCopyCmd(), btnOpt{small: true}).Clicked() {
					a.copy(c, sc.PipCommand(b.Name), locales.SettingsSkillsSelfCheckCopied())
				}
			}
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
				a.recheckSkill(sc, id)
			})
		}()
	}
}

func (a *app) recheckSkill(sc *SkillCheck, id string) {
	if sc == nil || sc.RunOne == nil {
		return
	}
	st := &a.auto
	st.skillCheckBusy = true
	st.skillCheckSeq++
	seq := st.skillCheckSeq
	go func() {
		ctx := a.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		item, err := sc.RunOne(ctx, id)
		a.post(func() {
			if seq != st.skillCheckSeq {
				return
			}
			st.skillCheckBusy = false
			if err != nil {
				st.skillCheckNote = skillCheckErrText(err)
				return
			}
			st.skillCheckLive = sc.Last()
			_ = item
			st.skillCheckNote = ""
		})
	}()
}

func (a *app) startSkillCheck(sc *SkillCheck) {
	st := &a.auto
	au := a.opt.Automation
	if au == nil || au.Skills == nil {
		return
	}
	enabled := 0
	for _, sk := range au.Skills.List() {
		if sk.Enabled {
			enabled++
		}
	}
	st.skillCheckNote = ""
	if enabled == 0 {
		st.skillCheckNote = locales.SettingsSkillsSelfCheckNoneEnabled()
		return
	}
	st.skillCheckBusy = true
	st.skillCheckSeq++
	seq := st.skillCheckSeq
	st.skillCheckLive = skills.CheckReport{}
	if st.skillRepair == nil {
		st.skillRepair = &skillRepairDraft{}
	}
	go func() {
		ctx := a.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		rep, err := sc.Run(ctx, func(item skills.SkillCheckItem) {
			a.post(func() {
				if seq != st.skillCheckSeq {
					return
				}
				st.skillCheckLive.Items = append(st.skillCheckLive.Items, item)
			})
		})
		a.post(func() {
			if seq != st.skillCheckSeq {
				return
			}
			st.skillCheckBusy = false
			if err != nil {
				st.skillCheckNote = skillCheckErrText(err)
				return
			}
			st.skillCheckLive = rep
			st.skillCheckNote = ""
		})
	}()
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