package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
)

// skillPerSkillEnv lists stored per-skill env names (set values from blocker rows).
func (a *app) skillPerSkillEnv(c *mg.Context, sc *SkillCheck, skillID string) {
	if sc == nil || sc.SkillEnvNames == nil {
		return
	}
	names := sc.SkillEnvNames(skillID)
	if len(names) == 0 {
		return
	}
	p := pal(c)
	mg.Column(c.Key("skill-env-"+skillID)).Gap(sp1).Padding(sp2, 0, 0, 0).FillWidth().Children(func() {
		mg.Text(c, locales.SettingsSkillsPerSkillEnvHeading()).FontSize(fsCaption).TextColor(p.ink3)
		for _, name := range names {
			name := name
			mg.Row(c.Key("pskill-"+skillID+"-"+name)).Gap(8).AlignItems(mg.Center).FillWidth().Children(func() {
				mg.Text(c, name).FontSize(fsSmall).Grow(1).MinWidth(0)
				if sc.SkillEnvDelete != nil && button(c.Key("pskill-del-"+skillID+"-"+name), locales.SettingsSkillsGlobalEnvRemove(), btnOpt{small: true}).Shrink(0).Clicked() {
					_ = sc.SkillEnvDelete(skillID, name)
					a.scheduleSkillCheck(sc, skillID)
				}
			})
		}
	})
}