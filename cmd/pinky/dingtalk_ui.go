package main

import (
	"github.com/DIYgod/pinky/internal/dingtalk"
	"github.com/DIYgod/pinky/ui"
)

func dingTalkUI(a *automation) *ui.DingTalk {
	if a == nil || a.Dingtalk == nil {
		return nil
	}
	return &ui.DingTalk{
		Get: func() dingtalk.Config { return a.Dingtalk.Get() },
		Set: func(cfg dingtalk.Config) error { return a.Dingtalk.Set(cfg) },
		CallbackURL: func() string {
			if a.remoteBase != nil {
				return dingtalk.CallbackURL(a.remoteBase())
			}
			return ""
		},
	}
}