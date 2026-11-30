package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/DIYgod/pinky/internal/api"
	"github.com/DIYgod/pinky/internal/backup"
	"github.com/DIYgod/pinky/internal/pilot"
	"github.com/DIYgod/pinky/internal/secret"
	"github.com/DIYgod/pinky/ui"
)

type systemKeychain struct{}

func (systemKeychain) Has(account string) bool { return secret.System().Has(account) }

func (systemKeychain) Get(ctx context.Context, account string) (string, error) {
	return secret.Get(ctx, secret.System(), account)
}

func (systemKeychain) Save(account, value string) error {
	return secret.System().Save(account, value)
}

func modelKeyAccounts(settings ui.Settings, dataDir string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = secret.ModelKeyAccount(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	add(settings.PilotConfig().KeyName())
	for _, svc := range pilot.Services() {
		add(pilot.KeyName(svc.ID, svc.API))
	}
	for id := range settings.PilotModels {
		if svc, ok := pilot.ServiceByID(id); ok {
			add(pilot.KeyName(svc.ID, svc.API))
		} else {
			add(pilot.KeyName(id, pilot.OpenAI))
			add(pilot.KeyName(id, pilot.Anthropic))
		}
	}
	for id := range settings.PilotURLs {
		if svc, ok := pilot.ServiceByID(id); ok {
			add(pilot.KeyName(svc.ID, svc.API))
		} else if id != "" {
			add(pilot.KeyName(id, pilot.OpenAI))
			add(pilot.KeyName(id, pilot.Anthropic))
		}
	}
	for _, acct := range modelAPIKeyAccounts(dataDir) {
		add(acct)
	}
	return out
}

func modelAPIKeyAccounts(dataDir string) []string {
	path := filepath.Join(dataDir, "model-apis.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f struct {
		Responses []struct {
			Service string `json:"service"`
		} `json:"responses"`
	}
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	var out []string
	for _, r := range f.Responses {
		id := r.Service
		if id == "" {
			continue
		}
		if svc, ok := pilot.ServiceByID(id); ok {
			out = append(out, pilot.KeyName(svc.ID, svc.API))
		} else {
			out = append(out, pilot.KeyName(id, pilot.OpenAI))
		}
	}
	return out
}

func exportBackup(ctx context.Context, dest string, dirs api.Dirs, settings ui.Settings) error {
	return backup.Export(ctx, dest, dirs, systemKeychain{}, modelKeyAccounts(settings, dirs.Data))
}

func importBackup(ctx context.Context, src string, dirs api.Dirs) error {
	return backup.Import(ctx, src, dirs, systemKeychain{})
}