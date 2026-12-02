package pilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/secret"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const dingTalkReplyWait = 4 * time.Minute

// DingTalkTurn is one user message and the assistant reply in a DingTalk conversation.
type DingTalkTurn struct {
	User      string
	Assistant string
}

// ReplyDingTalk answers one DingTalk message with Ask Pinky's model and desk-safe MCP tools.
func (r *Runner) ReplyDingTalk(ctx context.Context, cfg Config, userText string, history []DingTalkTurn) (string, error) {
	if r == nil {
		return "", errors.New("pilot: no runner")
	}
	userText = strings.TrimSpace(userText)
	if userText == "" {
		return "", ErrNoTask
	}
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return "", ErrNoModel
	}
	key, err := r.opt.Key(ctx, cfg.KeyName())
	if cfg.KeyOptional() && (errors.Is(err, secret.ErrNotFound) || err == nil) {
		key, err = strings.TrimSpace(key), nil
	}
	if errors.Is(err, secret.ErrNotFound) || err == nil && strings.TrimSpace(key) == "" && !cfg.KeyOptional() {
		return "", errors.New("pilot: no api key")
	}
	if err != nil {
		return "", err
	}
	key = strings.TrimSpace(key)

	ctx, cancel := context.WithTimeout(ctx, dingTalkReplyWait)
	defer cancel()

	sctx, scancel := context.WithCancel(context.Background())
	defer scancel()
	st, ct := sdk.NewInMemoryTransports()
	if err := r.opt.Server.ConnectUnattended(sctx, st, "dingtalk-chat"); err != nil {
		return "", err
	}
	cl := sdk.NewClient(&sdk.Implementation{Name: "pinky-dingtalk", Title: mcp.BuiltinName, Version: r.opt.Version}, nil)
	cs, err := cl.Connect(sctx, ct, nil)
	if err != nil {
		return "", err
	}
	defer cs.Close()

	tl, err := cs.ListTools(ctx, &sdk.ListToolsParams{})
	if err != nil {
		return "", err
	}
	var tools []tool
	for _, t := range tl.Tools {
		b, _ := json.Marshal(t.InputSchema)
		var s map[string]any
		if len(b) > 0 {
			_ = json.Unmarshal(b, &s)
		}
		tools = append(tools, tool{name: t.Name, description: t.Description, schema: s})
	}
	tools = chatTools(tools)
	tools = append(tools, finishTool)

	sys := systemPrompt(cfg, false) + `

You answer the person over DingTalk for OhoPinky on their Mac. Use skill_* and automation_cr_* tools to look up data (skills, automation runs, reports). Use webview_* only when a skill needs Pinky's embedded browser. Do not use phone_* tools.
When your answer is ready, call finish with outcome done and put the full reply to the user in summary. Write in the same language the user used.`
	if sp := routeText(r.opt.SkillPrompt); sp != "" {
		sys += "\n\n" + sp
	}
	if rp := routeText(r.opt.RoutePrompt); rp != "" {
		sys += "\n\n" + rp
	}

	m, err := newModel(cfg, key, r.opt.HTTPClient, sys, tools, r.opt.APIs)
	if err != nil {
		return "", err
	}

	ru := &run{r: r, read: map[string]bool{}}
	text := dingTalkMessage(userText, history)
	var results []result
	nudged := false
	for step := 0; step < 40; step++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		mctx, mcancel := context.WithCancel(ctx)
		t, err := m.send(mctx, results, text)
		mcancel()
		results, text = nil, ""
		if t != nil {
			r.opt.Usage.add(time.Now(), cfg, t.usage)
		}
		if err != nil {
			return "", redact(err, key)
		}
		if t.refused {
			return "模型拒绝回答该消息。", nil
		}
		if len(t.calls) == 0 {
			if plain := strings.TrimSpace(t.text); plain != "" {
				return plain, nil
			}
			if nudged {
				return "未能生成回复，请稍后再试。", nil
			}
			nudged = true
			text = nudge
			continue
		}
		for _, c := range t.calls {
			switch {
			case c.name == finishName:
				summary, _ := c.args["summary"].(string)
				summary = strings.TrimSpace(summary)
				if summary == "" {
					summary = "完成。"
				}
				return summary, nil
			case c.bad != "":
				results = append(results, result{id: c.id, text: "error: invalid_argument\n" + c.bad, isError: true})
				continue
			case leftOut[c.name] || !has(tools, c.name):
				results = append(results, result{id: c.id, text: "error: unknown_tool\nThere is no tool " + c.name + ".", isError: true})
				continue
			}
			res := ru.call(ctx, cs, c.name, c.args)
			if res.status == "approval_pending" {
				return "该操作需要在 Pinky 窗口里确认，请打开 Pinky 后重试。", nil
			}
			results = append(results, result{id: c.id, text: res.text, images: res.images, isError: res.isError})
		}
	}
	return "", fmt.Errorf("dingtalk: too many steps")
}

func dingTalkMessage(user string, history []DingTalkTurn) string {
	var b strings.Builder
	fmt.Fprintf(&b, "DingTalk message from the person:\n<task>\n")
	for _, t := range history {
		if u := strings.TrimSpace(t.User); u != "" {
			fmt.Fprintf(&b, "Earlier user: %s\n", u)
		}
		if a := strings.TrimSpace(t.Assistant); a != "" {
			fmt.Fprintf(&b, "Earlier assistant: %s\n", a)
		}
	}
	fmt.Fprintf(&b, "User: %s\n</task>\n\n", strings.TrimSpace(user))
	fmt.Fprintf(&b, "It is %s on their computer.\n", time.Now().Format("Monday 2 January 2006, 15:04 (MST)"))
	b.WriteString(summaryLanguage(user))
	return b.String()
}