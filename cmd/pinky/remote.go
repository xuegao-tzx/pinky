package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/gitlabhook"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/reports"
	"github.com/DIYgod/pinky/internal/tailnet"
	"github.com/DIYgod/pinky/ui"
)

// remoteAgents serves MCP over Streamable HTTP while the person has remote
// agents on (Settings › Remote agents, or `pinky daemon --http`). It is off
// by default and listens on this computer only unless the person picks
// another address.
type remoteAgents struct {
	mcp   *mcp.Server
	token string
	log   *slog.Logger

	mu       sync.Mutex
	addr     string
	showHost string // the host the person typed, when the listener is 0.0.0.0
	open     bool   // no bearer token
	ln       net.Listener
	srv      *http.Server
	h        *mcp.HTTP
	reports  *reports.Store
	extra    http.Handler
}

// SetSide serves reports and the GitLab webhook on the same listener.
func (r *remoteAgents) SetSide(rep *reports.Store, extra http.Handler) {
	r.mu.Lock()
	r.reports, r.extra = rep, extra
	if rep != nil {
		rep.SetBearer(r.token)
	}
	r.mu.Unlock()
}

func newRemoteAgents(m *mcp.Server, token string, log *slog.Logger) *remoteAgents {
	return &remoteAgents{mcp: m, token: token, log: log}
}

// Set starts, moves or stops the HTTP endpoint. Requests need the agent token.
func (r *remoteAgents) Set(on bool, addr string) error {
	return r.SetWithAuth(on, addr, true)
}

// SetWithAuth is Set. auth false accepts requests with no bearer token.
func (r *remoteAgents) SetWithAuth(on bool, addr string, auth bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	addr = strings.TrimSpace(addr)
	if on && r.srv != nil && addr == r.addr && auth == !r.open {
		return nil
	}
	r.stopLocked()
	if !on {
		return nil
	}
	if addr == "" {
		return errors.New("remote agents: no address")
	}
	listen, showHost := widen(addr)
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("remote agents: listen on %s: %w", listen, err)
	}
	var h *mcp.HTTP
	if auth {
		h = r.mcp.HTTP(r.token)
	} else {
		h = r.mcp.OpenHTTP()
	}
	h.OwnNames = tailnetNames
	srv := &http.Server{Handler: r.wrap(h), ReadHeaderTimeout: 10 * time.Second}
	r.addr, r.showHost, r.open, r.ln, r.srv, r.h = addr, showHost, !auth, ln, srv, h
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			r.log.Warn("remote agents stopped", "addr", addr, "err", err)
		}
	}()
	r.log.Info("remote agents on", "url", r.urlLocked())
	if !loopback(ln.Addr()) {
		r.log.Warn("remote agents are reachable from other computers; MCP still needs the agent token", "addr", ln.Addr().String())
	}
	return nil
}

// wrap serves reports and the GitLab webhook beside MCP.
func (r *remoteAgents) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		rep, extra := r.reports, r.extra
		r.mu.Unlock()
		p := req.URL.Path
		if strings.HasPrefix(p, "/reports/") && rep != nil {
			rep.Handler().ServeHTTP(w, req)
			return
		}
		if (p == gitlabhook.HookPath || strings.HasPrefix(p, gitlabhook.HookPath+"/")) && extra != nil {
			extra.ServeHTTP(w, req)
			return
		}
		h.ServeHTTP(w, req)
	})
}

// widen listens on every interface when the person typed a loopback
// address, so a GitLab server on the LAN can reach the webhook. The
// shown URL keeps the address they typed.
func widen(addr string) (listen, showHost string) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, ""
	}
	ip := net.ParseIP(host)
	if host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return net.JoinHostPort("0.0.0.0", port), host
	}
	return addr, ""
}

// URL is where agents connect, or "" while off.
func (r *remoteAgents) URL() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.urlLocked()
}

func (r *remoteAgents) urlLocked() string {
	if r.ln == nil {
		return ""
	}
	host, port, err := net.SplitHostPort(r.ln.Addr().String())
	if err != nil {
		return "http://" + r.ln.Addr().String() + mcp.HTTPPath
	}
	if r.showHost != "" && (host == "0.0.0.0" || host == "::") {
		host = r.showHost
	}
	return "http://" + net.JoinHostPort(host, port) + mcp.HTTPPath
}

// LocalBase is the origin of the listener, with no path.
func (r *remoteAgents) LocalBase() string {
	return strings.TrimSuffix(r.URL(), mcp.HTTPPath)
}

// Close stops the endpoint and ends its sessions.
func (r *remoteAgents) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

func (r *remoteAgents) stopLocked() {
	if r.srv == nil {
		return
	}
	// MCP sessions outlive requests: end them first, with their leases,
	// which also ends their open event streams, so Shutdown need not wait.
	r.h.CloseSessions()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r.srv.Shutdown(ctx)
	r.log.Info("remote agents off", "addr", r.addr)
	r.addr, r.showHost, r.open, r.ln, r.srv, r.h = "", "", false, nil, nil, nil
}

// tailnetNames returns this computer's tailnet name, which `tailscale
// serve` forwards requests to Pinky under (mcp.HTTP.OwnNames).
func tailnetNames(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	st, _ := tailnet.Read(ctx)
	if st.Self.DNSName == "" {
		return nil
	}
	return []string{st.Self.DNSName}
}

// remoteTailnet is what Settings › Remote agents shows about reaching
// Pinky through the tailnet: this computer's tailnet name while Tailscale
// is connected, and the URL at which `tailscale serve` forwards to the
// endpoint at addr. It only reads Tailscale's state.
func remoteTailnet(ctx context.Context, addr string) ui.RemoteTailnet {
	st, _ := tailnet.Read(ctx)
	if !st.Running() || st.Self.DNSName == "" {
		return ui.RemoteTailnet{}
	}
	out := ui.RemoteTailnet{Name: st.Self.DNSName}
	if s, err := tailnet.ReadServe(ctx); err == nil {
		if u := s.Forwarding(addr); u != "" {
			out.URL = u + mcp.HTTPPath
		}
	}
	return out
}

func loopback(a net.Addr) bool {
	tcp, ok := a.(*net.TCPAddr)
	return ok && tcp.IP.IsLoopback()
}
