package main

import (
	"github.com/DIYgod/pinky/internal/dingtalk"
	"github.com/DIYgod/pinky/ui"
)

func dingTalkUI(a *automation) *ui.DingTalk {
	if a == nil || a.Dingtalk == nil {
		return nil
	}
	applyStream := func(cfg dingtalk.Config) {
		if a.DingStream != nil {
			a.DingStream.Apply(cfg)
		}
	}
	return &ui.DingTalk{
		Get: func() dingtalk.Config { return a.Dingtalk.Get() },
		Set: func(cfg dingtalk.Config) error {
			if err := a.Dingtalk.Set(cfg); err != nil {
				return err
			}
			applyStream(cfg)
			return nil
		},
		Applied: applyStream,
		CallbackURL: func() string {
			if a.remoteBase != nil {
				return dingtalk.CallbackURL(a.remoteBase())
			}
			return ""
		},
	}
}