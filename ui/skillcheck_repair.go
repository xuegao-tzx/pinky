package ui

import (
	"context"
	"fmt"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/skills"
)

func (a *app) settingsSkillRepairChat(c *mg.Context, sc *SkillCheck, rep skills.CheckReport) {
	p := pal(c)
	st := &a.auto
	if st.skillRepairChat == nil {
		st.skillRepairChat = &skillRepairChatState{}
	}
	chat := st.skillRepairChat
	mg.Column(c).Gap(sp2).Margin(0, 0, sp2, 0).FillWidth().Children(func() {
		subHeading(c, locales.SettingsSkillsRepairChatHeading(), locales.SettingsSkillsRepairChatDesc())
		if sc.ModelConfigured != nil && !sc.ModelConfigured() {
			mg.Text(c, locales.SettingsSkillsSelfCheckNoModel()).FontSize(fsCaption).TextColor(p.ink3).LineHeight(1.4)
			return
		}
		if len(chat.lines) > 0 {
			mg.Column(c).Gap(sp1).Padding(sp1, 0).FillWidth().Children(func() {
				for i, line := range chat.lines {
					role := locales.SettingsSkillsRepairChatYou()
					color := p.ink2
					if line.Role == "assistant" {
						role = locales.SettingsSkillsRepairChatAssistant()
						color = p.ink3
					}
					mg.Column(c.Key(fmtKey("rch", i))).Gap(2).FillWidth().Children(func() {
						mg.Text(c, role).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(color)
						mg.Text(c, line.Text).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2).Selectable()
					})
				}
			})
		}
		if len(chat.pending) > 0 {
			mg.Column(c).Gap(sp1).Children(func() {
				mg.Text(c, locales.SettingsSkillsRepairChatSuggested()).FontSize(fsCaption).TextColor(p.ink3)
				for i, act := range chat.pending {
					act := act
					label := repairActionLabel(act)
					if button(c.Key(fmtKey("ract", i)), label, btnOpt{small: true, kind: btnPrimary}).Clicked() {
						a.applyRepairAction(c, sc, chat, act)
					}
				}
				if button(c.Key("ract-dismiss"), locales.SettingsSkillsRepairChatDismiss(), btnOpt{small: true}).Clicked() {
					chat.pending = nil
				}
			})
		}
		mg.TextInput(c.Key("repair-chat-draft"), &chat.draft).Placeholder(locales.SettingsSkillsRepairChatPlaceholder()).FillWidth()
		mg.Row(c).Gap(8).Children(func() {
			if chat.busy {
				spinner(c)
			}
			sendOpt := btnOpt{small: true, kind: btnPrimary}
			if chat.busy || strings.TrimSpace(chat.draft) == "" {
				sendOpt.kind = btnDefault
			}
			if button(c.Key("repair-chat-send"), locales.SettingsSkillsRepairChatSend(), sendOpt).Clicked() && !chat.busy {
				msg := strings.TrimSpace(chat.draft)
				if msg == "" || sc.RepairChat == nil {
					return
				}
				chat.draft = ""
				chat.lines = append(chat.lines, SkillRepairChatLine{Role: "user", Text: msg})
				chat.busy = true
				history := append([]SkillRepairChatLine(nil), chat.lines...)
				go func() {
					ctx := a.ctx
					if ctx == nil {
						ctx = context.Background()
					}
					reply, actions, err := sc.RepairChat(ctx, history)
					a.post(func() {
						chat.busy = false
						if err != nil {
							st.skillCheckNote = err.Error()
							return
						}
						if strings.TrimSpace(reply) != "" {
							chat.lines = append(chat.lines, SkillRepairChatLine{Role: "assistant", Text: reply})
						}
						chat.pending = filterRepairActions(actions, sc)
						_ = rep
					})
				}()
			}
		})
	})
}

func filterRepairActions(actions []skills.RepairAction, sc *SkillCheck) []skills.RepairAction {
	var out []skills.RepairAction
	for _, a := range actions {
		switch a.Type {
		case skills.RepairPipInstall, skills.RepairSetGlobalEnv, skills.RepairSetSkillEnv, skills.RepairAdoptHostEnv, skills.RepairCopyInstall:
			out = append(out, a)
		}
	}
	return out
}

func repairActionLabel(a skills.RepairAction) string {
	switch a.Type {
	case skills.RepairAdoptHostEnv:
		return locales.SettingsSkillsRepairActionAdopt(a.Name)
	case skills.RepairSetGlobalEnv:
		return locales.SettingsSkillsRepairActionSetGlobal(a.Name)
	case skills.RepairSetSkillEnv:
		return locales.SettingsSkillsRepairActionSetSkill(a.SkillID, a.Name)
	case skills.RepairPipInstall:
		return locales.SettingsSkillsRepairActionPip(a.Pkg)
	case skills.RepairCopyInstall:
		return locales.SettingsSkillsRepairActionCopy()
	default:
		return a.Type
	}
}

func (a *app) applyRepairAction(c *mg.Context, sc *SkillCheck, chat *skillRepairChatState, act skills.RepairAction) {
	st := &a.auto
	switch act.Type {
	case skills.RepairCopyInstall:
		if act.Hint != "" {
			a.copy(c, act.Hint, locales.SettingsSkillsSelfCheckCopied())
		}
	case skills.RepairPipInstall:
		if st.skillRepair == nil {
			st.skillRepair = &skillRepairDraft{}
		}
		st.skillRepair.pipOpen, st.skillRepair.pipPkg = true, act.Pkg
	default:
		if sc.ApplyRepair != nil {
			if err := sc.ApplyRepair(act); err != nil {
				st.skillCheckNote = err.Error()
				return
			}
		}
		if act.Type == skills.RepairAdoptHostEnv || act.Type == skills.RepairSetGlobalEnv || act.Type == skills.RepairSetSkillEnv {
			if sc.RunOne != nil && act.SkillID != "" {
				a.recheckSkill(sc, act.SkillID)
			} else if sc.Run != nil {
				a.startSkillCheck(sc)
			}
		}
	}
	chat.pending = nil
}

func fmtKey(prefix string, i int) string {
	return fmt.Sprintf("%s-%d", prefix, i)
}