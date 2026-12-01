package dingtalk

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// HookPath receives DingTalk robot callbacks on the remote agent listener.
const HookPath = "/dingtalk/hooks"

// Config is stored in dingtalk-bot.json under the app data directory.
type Config struct {
	Enabled       bool   `json:"enabled"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	SigningSecret string `json:"signing_secret"`
	WebhookURL    string `json:"webhook_url"`
}

// Store persists DingTalk robot settings on disk.
type Store struct {
	path string
	mu   sync.Mutex
	cfg  Config
}

// Open reads path or starts empty when missing.
func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	s := &Store{path: path}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := json.Unmarshal(b, &s.cfg); err != nil {
		return nil, err
	}
	return s, nil
}

// Get returns a copy of the saved config.
func (s *Store) Get() Config {
	if s == nil {
		return Config{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Set replaces the config and saves when path is set.
func (s *Store) Set(cfg Config) error {
	if s == nil {
		return errors.New("dingtalk: nil store")
	}
	s.mu.Lock()
	s.cfg = cfg
	path := s.path
	s.mu.Unlock()
	if path == "" {
		return nil
	}
	return s.save()
}

func (s *Store) save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// CallbackURL is the URL DingTalk should call for inbound messages.
func CallbackURL(publicBase string) string {
	publicBase = strings.TrimRight(strings.TrimSpace(publicBase), "/")
	if publicBase == "" {
		return ""
	}
	return publicBase + HookPath
}

// Handler serves signed robot callbacks and optional outbound webhook pings.
type Handler struct {
	Store   *Store
	Log     *slog.Logger
	Status  func() string
	Trigger func(ctx context.Context, text string) (string, error)
}

// ServeHTTP handles DingTalk robot HTTP callbacks (custom bot outgoing mode).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	if h == nil || h.Store == nil || !h.Store.Get().Enabled {
		http.Error(w, "off", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "body", http.StatusBadRequest)
		return
	}
	cfg := h.Store.Get()
	if sec := strings.TrimSpace(cfg.SigningSecret); sec != "" {
		if !verifySign(r, sec) {
			http.Error(w, "sign", http.StatusUnauthorized)
			return
		}
	}
	var in inbound
	if err := json.Unmarshal(body, &in); err != nil {
		http.Error(w, "json", http.StatusBadRequest)
		return
	}
	if in.groupWithoutMention() {
		writeJSON(w, map[string]any{"msgtype": "empty"})
		return
	}
	text := commandText(in.Text.Content)
	if text == "" {
		reply := "发送文字命令，例如：状态 / 帮助 / 触发测试"
		writeJSON(w, textReply(reply))
		_ = h.replySession(in.SessionWebhook, reply)
		return
	}
	reply, err := h.dispatch(r.Context(), text)
	if err != nil {
		if h.Log != nil {
			h.Log.Warn("dingtalk command", "err", err, "conversation", in.conversationKind())
		}
		reply = "命令失败：" + err.Error()
	}
	writeJSON(w, textReply(reply))
	_ = h.replySession(in.SessionWebhook, reply)
	_ = h.maybeNotify(cfg, reply)
}

type inbound struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
	ConversationType string `json:"conversationType"`
	ConversationID   string `json:"conversationId"`
	MsgID            string `json:"msgId"`
	SessionWebhook   string `json:"sessionWebhook"`
	IsInAtList       *bool  `json:"isInAtList"`
}

func (in inbound) conversationKind() string {
	switch strings.TrimSpace(in.ConversationType) {
	case "1":
		return "dm"
	case "2":
		return "group"
	default:
		if in.ConversationType == "" {
			return "unknown"
		}
		return in.ConversationType
	}
}

// groupWithoutMention ignores group chatter that did not @ the robot.
// A missing isInAtList (custom outgoing robots) still handles the text.
func (in inbound) groupWithoutMention() bool {
	if in.conversationKind() != "group" || in.IsInAtList == nil {
		return false
	}
	return !*in.IsInAtList
}

// commandText drops a leading @mention so group messages and DMs share commands.
func commandText(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "@") {
		if i := strings.IndexAny(raw, " \t\n"); i >= 0 {
			raw = strings.TrimSpace(raw[i+1:])
		} else {
			return ""
		}
	}
	return raw
}

func textReply(content string) map[string]any {
	return map[string]any{"msgtype": "text", "text": map[string]string{"content": content}}
}

func (h *Handler) dispatch(ctx context.Context, text string) (string, error) {
	lower := strings.ToLower(strings.TrimSpace(text))
	switch {
	case strings.Contains(lower, "帮助") || lower == "help":
		return "命令：\n· 状态 — skill 就绪与自动化 CR 概览\n· 触发测试 <项目/分支提示> — 重放最近一次 GitLab MR hook（本机）", nil
	case strings.Contains(lower, "状态") || lower == "status":
		if h.Status != nil {
			return h.Status(), nil
		}
		return "状态回调未配置。", nil
	case strings.HasPrefix(lower, "触发测试") || strings.HasPrefix(lower, "trigger"):
		arg := ""
		if i := strings.IndexByte(text, ' '); i >= 0 {
			arg = strings.TrimSpace(text[i+1:])
		}
		if h.Trigger == nil {
			return "", errors.New("触发未配置")
		}
		return h.Trigger(ctx, arg)
	default:
		return "未知命令。发送「帮助」查看可用命令。", nil
	}
}

func verifySign(r *http.Request, secret string) bool {
	ts := strings.TrimSpace(r.Header.Get("timestamp"))
	sign := strings.TrimSpace(r.Header.Get("sign"))
	if ts == "" || sign == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(ts + "\n" + secret))
	expect := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(sign), []byte(expect))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) replySession(sessionWebhook, text string) error {
	url := strings.TrimSpace(sessionWebhook)
	if url == "" || h == nil {
		return nil
	}
	return postText(url, text)
}

func (h *Handler) maybeNotify(cfg Config, text string) error {
	return postText(cfg.WebhookURL, text)
}

func postText(url, text string) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil
	}
	b, err := json.Marshal(textReply(text))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("dingtalk webhook: %s", res.Status)
	}
	return nil
}
