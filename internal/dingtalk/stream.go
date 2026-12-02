package dingtalk

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"
	"github.com/open-dingtalk/dingtalk-stream-sdk-go/client"
)

// Stream maintains a DingTalk Stream push connection (recommended for corp app robots).
type Stream struct {
	Handler *Handler
	Log     *slog.Logger

	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	cli     *client.StreamClient
	replier *chatbot.ChatbotReplier
}

// NewStream builds a stream client supervisor tied to the shared message handler.
func NewStream(h *Handler, log *slog.Logger) *Stream {
	if log == nil {
		log = slog.Default()
	}
	return &Stream{Handler: h, Log: log, replier: chatbot.NewChatbotReplier()}
}

// Apply starts or stops the stream from the saved robot config.
func (s *Stream) Apply(cfg Config) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	if !cfg.Enabled {
		return
	}
	id := strings.TrimSpace(cfg.ClientID)
	sec := strings.TrimSpace(cfg.ClientSecret)
	if id == "" || sec == "" {
		if s.Log != nil {
			s.Log.Info("dingtalk stream off: need App Client ID and secret in Settings › Automation")
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	cli := client.NewStreamClient(client.WithAppCredential(client.NewAppCredentialConfig(id, sec)))
	h := s.Handler
	log := s.Log
	replier := s.replier
	cli.RegisterChatBotCallbackRouter(func(ctx context.Context, data *chatbot.BotCallbackDataModel) ([]byte, error) {
		if h == nil || data == nil {
			return []byte(""), nil
		}
		in := inboundFromStream(data)
		reply, empty := h.handleInbound(ctx, in)
		if empty {
			return []byte(""), nil
		}
		webhook := strings.TrimSpace(data.SessionWebhook)
		if webhook != "" && replier != nil {
			if err := replier.SimpleReplyText(ctx, webhook, []byte(reply)); err != nil && log != nil {
				log.Warn("dingtalk stream reply", "err", err)
			}
		}
		return []byte(""), nil
	})
	if err := cli.Start(ctx); err != nil {
		cancel()
		if log != nil {
			log.Warn("dingtalk stream start", "err", err)
		}
		return
	}
	s.cancel = cancel
	s.cli = cli
	s.running = true
	if log != nil {
		log.Info("dingtalk stream connected", "client_id", id)
	}
}

// Close stops an active stream connection.
func (s *Stream) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Stream) stopLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.cli != nil {
		done := make(chan struct{})
		cli := s.cli
		go func() {
			defer close(done)
			cli.Close()
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		s.cli = nil
	}
	s.running = false
}

func inboundFromStream(data *chatbot.BotCallbackDataModel) inbound {
	var at *bool
	if strings.TrimSpace(data.ConversationType) == "2" {
		b := data.IsInAtList
		at = &b
	}
	return inbound{
		MsgType:          data.Msgtype,
		Text:             struct{ Content string `json:"content"` }{Content: data.Text.Content},
		ConversationType: data.ConversationType,
		ConversationID:   data.ConversationId,
		MsgID:            data.MsgId,
		SessionWebhook:   data.SessionWebhook,
		IsInAtList:       at,
	}
}