package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/dingtalk"
)

// DingTalk wires Settings › Automation DingTalk robot config.
type DingTalk struct {
	Get         func() dingtalk.Config
	Set         func(dingtalk.Config) error
	Applied     func(dingtalk.Config)
	CallbackURL func() string
}

type dingTalkDraft struct {
	clientID      string
	clientSecret  string
	signingSecret string
	webhookURL    string
}

func (a *app) dingTalkSection(c *mg.Context, dt *DingTalk, st *automationState) {
	if dt == nil || dt.Get == nil || dt.Set == nil {
		return
	}
	if st.dingTalk == nil {
		cfg := dt.Get()
		st.dingTalk = &dingTalkDraft{
			clientID:      cfg.ClientID,
			clientSecret:  cfg.ClientSecret,
			signingSecret: cfg.SigningSecret,
			webhookURL:    cfg.WebhookURL,
		}
	}
	d := st.dingTalk
	enabled := dt.Get().Enabled
	mg.Column(c).Gap(10).Children(func() {
		settingsHeading(c, locales.SettingsDingTalkHeading(), locales.SettingsDingTalkDesc())
		group(c).Children(func() {
			settingRow(c, locales.SettingsDingTalkEnabled(), "", true, func() {
				onOffButtons(c, "dingtalk-on", enabled, func(v bool) {
					cfg := dt.Get()
					cfg.Enabled = v
					if err := dt.Set(cfg); err != nil {
						st.note = err.Error()
						return
					}
					if dt.Applied != nil {
						dt.Applied(cfg)
					}
				})
			})
			if url := strings.TrimSpace(func() string {
				if dt.CallbackURL != nil {
					return dt.CallbackURL()
				}
				return ""
			}()); url != "" {
				a.copyRow(c, locales.SettingsDingTalkCallback(), url, url, locales.CrCopy(), locales.CrCopied(), false)
			}
			settingRow(c, locales.SettingsDingTalkClientID(), "", false, func() {
				mg.TextInput(c.Key("dingtalk-client-id"), &d.clientID).Width(220)
			})
			settingRow(c, locales.SettingsDingTalkClientSecret(), "", false, func() {
				mg.TextInput(c.Key("dingtalk-client-secret"), &d.clientSecret).Password().Width(220)
			})
			settingRow(c, locales.SettingsDingTalkSigningSecret(), "", false, func() {
				mg.TextInput(c.Key("dingtalk-sign-secret"), &d.signingSecret).Password().Width(220)
			})
			settingRow(c, locales.SettingsDingTalkWebhook(), "", true, func() {
				mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
					mg.TextInput(c.Key("dingtalk-webhook"), &d.webhookURL).Width(280)
					if button(c.Key("dingtalk-save"), locales.SettingsDingTalkSave(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
						cfg := dt.Get()
						cfg.ClientID = strings.TrimSpace(d.clientID)
						cfg.ClientSecret = strings.TrimSpace(d.clientSecret)
						cfg.SigningSecret = strings.TrimSpace(d.signingSecret)
						cfg.WebhookURL = strings.TrimSpace(d.webhookURL)
						if err := dt.Set(cfg); err != nil {
							st.note = err.Error()
						} else {
							st.note = locales.SettingsDingTalkSaved()
						}
					}
				})
			})
		})
	})
}