package gateway

import (
	"context"
	"path/filepath"
	"testing"
)

func TestDisconnectAndDeleteAgent(t *testing.T) {
	g, _ := newTestGateway(t, func(o *Options) {
		o.DataDir = filepath.Join(t.TempDir(), "data")
	})
	g.SetAgentScope("Claude Code", Scope{Mode: ScopeEverything})
	s := g.OpenSession(AgentInfo{Name: "Claude Code", Client: "claude-code"})
	g.rec.flush()
	list, err := g.Agents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found AgentView
	for _, a := range list {
		if a.Name == "Claude Code" {
			found = a
		}
	}
	if !found.Approved || !found.Connected {
		t.Fatalf("before disconnect: %+v", found)
	}
	if err := g.DisconnectAgent("Claude Code"); err != nil {
		t.Fatal(err)
	}
	if !s.closed {
		t.Fatal("the session is still open")
	}
	list, _ = g.Agents(context.Background())
	found = AgentView{}
	for _, a := range list {
		if a.Name == "Claude Code" {
			found = a
		}
	}
	if !found.Approved || found.Connected || found.Name == "" {
		t.Fatalf("after disconnect: %+v", found)
	}
	again := g.OpenSession(AgentInfo{Name: "Claude Code"})
	if err := g.DeleteAgent(context.Background(), "Claude Code"); err != nil {
		t.Fatal(err)
	}
	if !again.closed {
		t.Fatal("delete left the session open")
	}
	g.rec.flush()
	list, _ = g.Agents(context.Background())
	for _, a := range list {
		if a.Name == "Claude Code" {
			t.Fatalf("still listed: %+v", a)
		}
	}
	if _, ok, err := g.store.Agent(context.Background(), "Claude Code"); err != nil || ok {
		t.Fatalf("still saved: ok=%v err=%v", ok, err)
	}
}
