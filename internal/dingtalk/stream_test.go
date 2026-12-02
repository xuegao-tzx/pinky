package dingtalk

import (
	"context"
	"testing"

	"github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"
)

func TestInboundFromStreamGroupMention(t *testing.T) {
	in := inboundFromStream(&chatbot.BotCallbackDataModel{
		ConversationType: "2",
		IsInAtList:       true,
		Text:             chatbot.BotCallbackDataTextModel{Content: "@bot 状态"},
	})
	if in.IsInAtList == nil || !*in.IsInAtList {
		t.Fatal("expected at list")
	}
	st, _ := Open("")
	_ = st.Set(Config{Enabled: true})
	h := &Handler{Store: st, Chat: func(context.Context, string, string, []ChatTurn) (string, error) { return "ok", nil }}
	reply, empty := h.handleInbound(context.Background(), in)
	if empty || reply != "ok" {
		t.Fatalf("empty=%v reply=%q", empty, reply)
	}
}

func TestInboundFromStreamIgnoresUnmentionedGroup(t *testing.T) {
	in := inboundFromStream(&chatbot.BotCallbackDataModel{
		ConversationType: "2",
		IsInAtList:       false,
		Text:             chatbot.BotCallbackDataTextModel{Content: "状态"},
	})
	h := &Handler{Store: mustStore(t), Chat: func(context.Context, string, string, []ChatTurn) (string, error) { return "ok", nil }}
	_, empty := h.handleInbound(context.Background(), in)
	if !empty {
		t.Fatal("group without @ should be ignored")
	}
}

func mustStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	return st
}