package pilot

import (
	"context"
	"net/http"
	"strings"
	"time"
)

const completeWait = 3 * time.Minute

// CompleteText sends one user message with no tools and returns the model's
// reply text. It is for one-shot work such as HTML report layout.
func CompleteText(ctx context.Context, cfg Config, key string, hc *http.Client, system, user string) (string, usage, error) {
	cfg = cfg.Normalize()
	user = strings.TrimSpace(user)
	if user == "" {
		return "", usage{}, ErrNoModel
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, completeWait)
	defer cancel()
	m, err := newModel(cfg, key, hc, system, nil, nil)
	if err != nil {
		return "", usage{}, err
	}
	t, err := m.send(ctx, nil, user)
	if err != nil {
		return "", usage{}, err
	}
	return strings.TrimSpace(t.text), t.usage, nil
}