package dingtalk

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCommandTextStripsMention(t *testing.T) {
	if got := commandText("  @OhoPinky  状态  "); got != "状态" {
		t.Fatalf("got %q", got)
	}
	if got := commandText("帮助"); got != "帮助" {
		t.Fatalf("dm got %q", got)
	}
}

func TestHandlerDMAndGroup(t *testing.T) {
	st, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set(Config{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	var sessionBody string
	session := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sessionBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer session.Close()

	h := &Handler{
		Store: st,
		Chat: func(_ context.Context, convID, text string, _ []ChatTurn) (string, error) {
			return "echo:" + text + "@" + convID, nil
		},
	}

	dm := postBot(t, h, `{"msgtype":"text","conversationType":"1","conversationId":"dm1","text":{"content":"你好"}}`)
	if !strings.Contains(dm, "echo:你好@dm1") {
		t.Fatalf("dm reply %s", dm)
	}
	help := postBot(t, h, `{"msgtype":"text","conversationType":"1","text":{"content":"/help"}}`)
	if !strings.Contains(help, "Ask Pinky") {
		t.Fatalf("help reply %s", help)
	}
	group := postBot(t, h, `{"msgtype":"text","conversationType":"2","isInAtList":true,"sessionWebhook":"`+session.URL+`","conversationId":"g1","text":{"content":"@机器人 查一下"}}`)
	if !strings.Contains(group, "echo:查一下@g1") {
		t.Fatalf("group reply %s", group)
	}
	if !strings.Contains(sessionBody, "查一下") {
		t.Fatalf("session webhook %s", sessionBody)
	}
	ignored := postBot(t, h, `{"msgtype":"text","conversationType":"2","isInAtList":false,"text":{"content":"状态"}}`)
	if strings.Contains(ignored, "echo:") {
		t.Fatalf("group without mention should be ignored: %s", ignored)
	}
}

func TestHandlerRejectsBadSign(t *testing.T) {
	st, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set(Config{Enabled: true, SigningSecret: "sek"}); err != nil {
		t.Fatal(err)
	}
	h := &Handler{Store: st, Chat: func(context.Context, string, string, []ChatTurn) (string, error) { return "ok", nil }}
	req := httptest.NewRequest(http.MethodPost, HookPath, strings.NewReader(`{"text":{"content":"状态"}}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rec.Code)
	}
}

func postBot(t *testing.T, h *Handler, body string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, HookPath, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}
