package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/skills"
)

// skillGlobalEnvInline is a compact global env editor shown only when a skill
// readiness check needs variables the login shell does not satisfy.
func (a *app) skillGlobalEnvInline(c *mg.Context, sc *SkillCheck) {
	if sc.GlobalEnvSet == nil {
		return
	}
	p := pal(c)
	st := &a.auto
	if st.skillGlobal == nil {
		st.skillGlobal = &skillGlobalDraft{}
	}
	d := st.skillGlobal
	mg.Column(c.Key("skill-genv-inline")).Gap(sp2).Padding(sp2, 0, 0, 0).FillWidth().Children(func() {
		subHeading(c, locales.SettingsSkillsGlobalEnvHeading(), locales.SettingsSkillsGlobalEnvDesc())
		names := []string{}
		if sc.GlobalEnvNames != nil {
			names = sc.GlobalEnvNames()
		}
		for _, name := range names {
			name := name
			mg.Row(c.Key("genv-"+name)).Gap(8).AlignItems(mg.Center).FillWidth().Children(func() {
				mg.Text(c, name).FontSize(fsSmall).FontWeight(fwSemibold).Grow(1).MinWidth(0)
				if button(c.Key("genv-del-"+name), locales.SettingsSkillsGlobalEnvRemove(), btnOpt{small: true}).Shrink(0).Clicked() {
					if sc.GlobalEnvDelete != nil {
						_ = sc.GlobalEnvDelete(name)
					}
				}
			})
		}
		mg.Column(c).Gap(sp1).FillWidth().Children(func() {
			mg.Text(c, locales.SettingsSkillsGlobalEnvName()).FontSize(fsCaption).TextColor(p.ink3)
			mg.TextInput(c.Key("genv-name"), &d.name).Placeholder("ACCESS_KEY").FillWidth()
			mg.Text(c, locales.SettingsSkillsGlobalEnvValue()).FontSize(fsCaption).TextColor(p.ink3)
			mg.TextInput(c.Key("genv-value"), &d.value).Password().FillWidth()
			mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
				if button(c.Key("genv-save"), locales.SettingsSkillsGlobalEnvSave(), btnOpt{small: true, kind: btnPrimary}).Shrink(0).Clicked() {
					n := strings.TrimSpace(d.name)
					if n == "" {
						st.skillCheckNote = locales.SettingsSkillsGlobalEnvNameRequired()
						return
					}
					if err := sc.GlobalEnvSet(n, d.value); err != nil {
						st.skillCheckNote = err.Error()
						return
					}
					d.name, d.value = "", ""
					st.skillCheckNote = ""
					a.scheduleAllSkillChecks(sc)
				}
				if sc.HostEnvPresent != nil && strings.TrimSpace(d.name) != "" && sc.HostEnvPresent(strings.TrimSpace(d.name)) {
					if button(c.Key("genv-adopt"), locales.SettingsSkillsGlobalEnvAdopt(), btnOpt{small: true}).Shrink(0).Clicked() {
						n := strings.TrimSpace(d.name)
						if sc.ApplyRepair != nil {
							if err := sc.ApplyRepair(skills.RepairAction{Type: skills.RepairAdoptHostEnv, Name: n}); err != nil {
								st.skillCheckNote = err.Error()
							} else {
								d.value = ""
								st.skillCheckNote = locales.SettingsSkillsGlobalEnvAdopted(n)
								a.scheduleAllSkillChecks(sc)
							}
						}
					}
				}
			})
		})
	})
}