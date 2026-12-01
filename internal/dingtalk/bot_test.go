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

	var triggered string
	h := &Handler{
		Store:  st,
		Status: func() string { return "Skill 就绪：1 ready" },
		Trigger: func(_ context.Context, text string) (string, error) {
			triggered = text
			return "已触发 " + text, nil
		},
	}

	dm := postBot(t, h, `{"msgtype":"text","conversationType":"1","text":{"content":"状态"}}`)
	if !strings.Contains(dm, "Skill 就绪") {
		t.Fatalf("dm reply %s", dm)
	}
	group := postBot(t, h, `{"msgtype":"text","conversationType":"2","isInAtList":true,"sessionWebhook":"`+session.URL+`","text":{"content":"@机器人 状态"}}`)
	if !strings.Contains(group, "Skill 就绪") {
		t.Fatalf("group reply %s", group)
	}
	if !strings.Contains(sessionBody, "Skill 就绪") {
		t.Fatalf("session webhook %s", sessionBody)
	}
	ignored := postBot(t, h, `{"msgtype":"text","conversationType":"2","isInAtList":false,"text":{"content":"状态"}}`)
	if strings.Contains(ignored, "Skill 就绪") {
		t.Fatalf("group without mention should be ignored: %s", ignored)
	}
	fired := postBot(t, h, `{"msgtype":"text","conversationType":"1","text":{"content":"触发测试 mr-7058"}}`)
	if !strings.Contains(fired, "已触发") || triggered != "mr-7058" {
		t.Fatalf("trigger reply %s hint %q", fired, triggered)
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
	h := &Handler{Store: st, Status: func() string { return "ok" }}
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
