package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/DIYgod/pinky/internal/dingtalk"
	"github.com/DIYgod/pinky/internal/pilot"
	"github.com/DIYgod/pinky/internal/secret"
	"github.com/DIYgod/pinky/ui"
)

func openDingTalk(dataDir string, log *slog.Logger) (*dingtalk.Store, *dingtalk.Handler) {
	if log == nil {
		log = slog.Default()
	}
	st, err := dingtalk.Open(filepath.Join(dataDir, "dingtalk-bot.json"))
	if err != nil {
		log.Warn("dingtalk config", "err", err)
		st, _ = dingtalk.Open("")
	}
	return st, &dingtalk.Handler{Store: st, Log: log}
}

func (a *automation) wireDingTalkChat(ask *pilot.Runner, settings func() (ui.Settings, bool), log *slog.Logger) {
	if a == nil || a.DingBot == nil || ask == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	a.DingBot.Chat = func(ctx context.Context, _ string, text string, hist []dingtalk.ChatTurn) (string, error) {
		set, ok := settings()
		if !ok || !set.AskPinky {
			return "请在 Pinky 设置 › Agents 中开启 Ask Pinky。", nil
		}
		cfg := set.PilotConfig().Normalize()
		if strings.TrimSpace(cfg.Model) == "" {
			return "请先在 Pinky 设置中配置 Ask Pinky 的模型。", nil
		}
		var turns []pilot.DingTalkTurn
		for _, t := range hist {
			turns = append(turns, pilot.DingTalkTurn{User: t.User, Assistant: t.Assistant})
		}
		reply, err := ask.ReplyDingTalk(ctx, cfg, text, turns)
		if err != nil {
			if errors.Is(err, pilot.ErrNoModel) {
				return "未配置模型。", nil
			}
			if errors.Is(err, secret.ErrNotFound) || strings.Contains(err.Error(), "api key") {
				return "缺少模型 API 密钥，请在 Pinky 设置中添加。", nil
			}
			log.Warn("dingtalk chat", "err", err)
			return "处理失败：" + err.Error(), nil
		}
		return reply, nil
	}
}