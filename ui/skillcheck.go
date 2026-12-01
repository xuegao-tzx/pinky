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

// SkillCheck runs inspect-only reviews of enabled skills.
type SkillCheck struct {
	Last func() skills.CheckReport
	Run  func(ctx context.Context, onItem func(skills.SkillCheckItem)) (skills.CheckReport, error)
}

func (a *app) settingsSkillCheck(c *mg.Context, au *Automation) {
	p := pal(c)
	st := &a.auto
	sc := au.SkillCheck
	if sc == nil {
		return
	}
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
	rep := sc.Last()
	if len(st.skillCheckLive.Items) > 0 {
		rep = st.skillCheckLive
	}
	if len(rep.Items) == 0 {
		return
	}
	when := ""
	if !rep.At.IsZero() {
		when = rep.At.Local().Format(time.RFC3339)
	}
	if when != "" {
		mg.Text(c, locales.SettingsSkillsSelfCheckAt(when)).FontSize(fsCaption).TextColor(p.ink3)
	}
	if rep.Summary != "" {
		mg.Text(c, rep.Summary).FontSize(fsSmall).TextColor(p.ink2)
	}
	for _, it := range rep.Items {
		it := it
		color := p.ink2
		icon := icCheck
		switch it.Status {
		case skills.CheckPass:
			color = p.green
		case skills.CheckFailed:
			color = p.red
			icon = icX
		default:
			color = p.amber
			icon = icAlert
		}
		mg.Column(c).Gap(2).Children(func() {
			mg.Row(c).Gap(6).AlignItems(mg.Start).Children(func() {
				mg.Icon(c, icon).FontSize(iconSmall).TextColor(color).Margin(2, 0, 0, 0)
				mg.Column(c).Grow(1).MinWidth(0).Children(func() {
					mg.Text(c, it.Name).FontSize(fsSmall).FontWeight(fwSemibold)
					if s := skillCheckStatusLabel(it.Status); s != "" {
						mg.Text(c, s).FontSize(fsCaption).TextColor(color)
					}
					if it.Summary != "" {
						mg.Text(c, it.Summary).FontSize(fsCaption).TextColor(p.ink3).Selectable()
					}
				})
			})
		})
	}
}

func skillCheckStatusLabel(status string) string {
	switch status {
	case skills.CheckPass:
		return locales.SettingsSkillsSelfCheckPass()
	case skills.CheckFailed:
		return locales.SettingsSkillsSelfCheckFailed()
	default:
		return locales.SettingsSkillsSelfCheckIssues()
	}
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
	if errors.Is(err, skills.ErrModelNotConfigured) {
		return locales.SettingsSkillsSelfCheckNoModel()
	}
	return fmt.Sprintf("%v", err)
}