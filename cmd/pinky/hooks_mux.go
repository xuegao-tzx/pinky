package main

import (
	"net/http"

	"github.com/DIYgod/pinky/internal/dingtalk"
	"github.com/DIYgod/pinky/internal/gitlabhook"
)

// hooksMux serves GitLab and DingTalk webhooks on one listener.
type hooksMux struct {
	gitlab *gitlabhook.Handler
	ding   *dingtalk.Handler
}

func (m hooksMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case dingtalk.HookPath:
		if m.ding != nil {
			m.ding.ServeHTTP(w, r)
			return
		}
	case gitlabhook.HookPath:
		if m.gitlab != nil {
			m.gitlab.ServeHTTP(w, r)
			return
		}
	}
	http.NotFound(w, r)
}