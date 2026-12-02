//go:build integration

package dingtalk

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestStreamLive dials DingTalk Stream when DINGTALK_CLIENT_ID and DINGTALK_CLIENT_SECRET are set.
func TestStreamLive(t *testing.T) {
	id := strings.TrimSpace(os.Getenv("DINGTALK_CLIENT_ID"))
	sec := strings.TrimSpace(os.Getenv("DINGTALK_CLIENT_SECRET"))
	if id == "" || sec == "" {
		t.Skip("set DINGTALK_CLIENT_ID and DINGTALK_CLIENT_SECRET")
	}
	st, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{Store: st, Chat: func(context.Context, string, string, []ChatTurn) (string, error) { return "pong", nil }}
	s := NewStream(h, nil)
	s.Apply(Config{Enabled: true, ClientID: id, ClientSecret: sec})
	defer s.Close()
	time.Sleep(8 * time.Second)
}