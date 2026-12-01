package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/dingtalk"
	"github.com/DIYgod/pinky/internal/gitlabhook"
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

func (a *automation) wireDingTalk(h *dingtalk.Handler, localBase func() string) {
	if a == nil || h == nil {
		return
	}
	h.Status = func() string {
		s := dingtalk.SkillCheckSummary(a.dataDir)
		if a.Projects != nil {
			if n := len(a.Projects.List()); n > 0 {
				s += fmt.Sprintf("\n自动化 CR 项目：%d 个已保存。", n)
			}
		}
		return s
	}
	h.Trigger = func(ctx context.Context, hint string) (string, error) {
		if a.Hook == nil || a.Projects == nil {
			return "", fmt.Errorf("gitlab hook 未就绪")
		}
		bodyPath := filepath.Join(a.dataDir, "gitlab-replay.json")
		body, err := os.ReadFile(bodyPath)
		if err != nil {
			return "", fmt.Errorf("缺少 %s（粘贴 GitLab MR webhook JSON）: %w", bodyPath, err)
		}
		// Fresh dedupe key so local replays are not dropped as duplicate.
		var raw map[string]any
		if err := json.Unmarshal(body, &raw); err == nil {
			if oa, ok := raw["object_attributes"].(map[string]any); ok {
				oa["updated_at"] = time.Now().Format("2006-01-02 15:04:05 -0700")
			}
			body, _ = json.Marshal(raw)
		}
		var proj gitlabhook.Project
		ok := false
		for _, p := range a.Projects.List() {
			if strings.TrimSpace(p.Secret) != "" {
				proj = p
				ok = true
				break
			}
		}
		if !ok {
			return "", fmt.Errorf("没有配置 webhook 密钥的项目")
		}
		base := strings.TrimRight(strings.TrimSpace(localBase()), "/")
		if base == "" {
			base = "http://127.0.0.1:7465"
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+gitlabhook.HookPath, strings.NewReader(string(body)))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Gitlab-Event", "Merge Request Hook")
		req.Header.Set("X-Gitlab-Event-UUID", fmt.Sprintf("dingtalk-replay-%d", time.Now().UnixNano()))
		req.Header.Set("X-Gitlab-Token", proj.Secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		if res.StatusCode/100 != 2 {
			return "", fmt.Errorf("hook 返回 %s", res.Status)
		}
		return fmt.Sprintf("已 POST 本机 %s（hint=%q）", gitlabhook.HookPath, hint), nil
	}
}