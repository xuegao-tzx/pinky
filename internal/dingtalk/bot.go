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

const (
	chatHistoryMax = 8
	chatPostWait   = 5 * time.Minute
)

// ChatFunc runs Ask Pinky for one DingTalk user message (convID for history).
type ChatFunc func(ctx context.Context, convID, text string, history []chatTurn) (string, error)

// Handler serves signed robot callbacks and optional outbound webhook pings.
type Handler struct {
	Store   *Store
	Log     *slog.Logger
	Chat    ChatFunc

	chatMu   sync.Mutex
	chatHist map[string][]chatTurn
}

// ChatTurn is one prior message in a DingTalk conversation.
type ChatTurn struct {
	User      string
	Assistant string
}

type chatTurn = ChatTurn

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
	reply, empty := h.handleInbound(r.Context(), in)
	if empty {
		writeJSON(w, map[string]any{"msgtype": "empty"})
		return
	}
	writeJSON(w, textReply(reply))
	_ = h.replySession(in.SessionWebhook, reply)
	_ = h.maybeNotify(cfg, reply)
}

// handleInbound runs DingTalk command routing for HTTP and Stream callbacks.
// empty is true when a group message did not @ the robot and should be ignored.
func (h *Handler) handleInbound(ctx context.Context, in inbound) (reply string, empty bool) {
	if in.groupWithoutMention() {
		return "", true
	}
	text := commandText(in.Text.Content)
	if text == "" {
		return "发送文字，或输入 帮助 /help 查看说明。", false
	}
	reply, err := h.dispatch(ctx, in.ConversationID, text)
	if err != nil {
		if h.Log != nil {
			h.Log.Warn("dingtalk command", "err", err, "conversation", in.conversationKind())
		}
		return "命令失败：" + err.Error(), false
	}
	return reply, false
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

func isHelpCommand(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	switch lower {
	case "help", "/help", "帮助", "?":
		return true
	default:
		return false
	}
}

func (h *Handler) dispatch(ctx context.Context, convID, text string) (string, error) {
	if isHelpCommand(text) {
		return `OhoPinky 钉钉助手（Ask Pinky）
· 直接发消息：由本机大模型回答，可用 skill、自动化 CR 等工具查数据
· 帮助：发送 帮助 或 /help
需在 Pinky 设置中开启 Ask Pinky 并配置模型密钥。`, nil
	}
	if h.Chat == nil {
		return "Ask Pinky 未就绪：请打开 Pinky，在设置中开启 Ask Pinky 并配置模型。", nil
	}
	convID = strings.TrimSpace(convID)
	if convID == "" {
		convID = "default"
	}
	hist := h.history(convID)
	reply, err := h.Chat(ctx, convID, text, hist)
	if err != nil {
		return "", err
	}
	h.appendHistory(convID, text, reply)
	return reply, nil
}

func (h *Handler) history(convID string) []chatTurn {
	if h == nil {
		return nil
	}
	h.chatMu.Lock()
	defer h.chatMu.Unlock()
	if h.chatHist == nil {
		return nil
	}
	return append([]chatTurn(nil), h.chatHist[convID]...)
}

func (h *Handler) appendHistory(convID, user, assistant string) {
	if h == nil {
		return
	}
	h.chatMu.Lock()
	defer h.chatMu.Unlock()
	if h.chatHist == nil {
		h.chatHist = map[string][]chatTurn{}
	}
	t := h.chatHist[convID]
	t = append(t, chatTurn{User: user, Assistant: assistant})
	if len(t) > chatHistoryMax {
		t = t[len(t)-chatHistoryMax:]
	}
	h.chatHist[convID] = t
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
	ctx, cancel := context.WithTimeout(context.Background(), chatPostWait)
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
