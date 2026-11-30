package main

import (
	"context"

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

func modelKeyAccounts(settings ui.Settings) []string {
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
	return out
}

func exportBackup(ctx context.Context, dest string, dirs api.Dirs, settings ui.Settings) error {
	return backup.Export(ctx, dest, dirs, systemKeychain{}, modelKeyAccounts(settings))
}

func importBackup(ctx context.Context, src string, dirs api.Dirs) error {
	return backup.Import(ctx, src, dirs, systemKeychain{})
}