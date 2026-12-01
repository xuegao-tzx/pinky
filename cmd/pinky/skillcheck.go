package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/pilot"
	"github.com/DIYgod/pinky/internal/skills"
	"github.com/DIYgod/pinky/ui"
	"github.com/egoist/mygo/i18n"
)

type skillCheckService struct {
	lib     *skills.Library
	store   *skills.CheckStore
	checker skills.Checker
	usage   *pilot.Usage

	mu      sync.Mutex
	running bool
}

func openSkillCheck(lib *skills.Library, dataDir string, usage *pilot.Usage, askCfg func() (ui.Settings, bool), log *slog.Logger) *skillCheckService {
	if lib == nil {
		return nil
	}
	st, err := skills.OpenCheckStore(filepath.Join(dataDir, "skill-check.json"))
	if err != nil && log != nil {
		log.Warn("skill check store", "err", err)
	}
	s := &skillCheckService{lib: lib, store: st, usage: usage}
	s.checker = skills.Checker{
		Ready: func() error {
			if askCfg == nil {
				return skills.ErrModelNotConfigured
			}
			set, ok := askCfg()
			if !ok || !set.AskPinky || strings.TrimSpace(set.PilotConfig().Model) == "" {
				return skills.ErrModelNotConfigured
			}
			return nil
		},
		Complete: func(ctx context.Context, system, user string) (string, error) {
			if askCfg == nil {
				return "", skills.ErrModelNotConfigured
			}
			set, ok := askCfg()
			if !ok || !set.AskPinky {
				return "", skills.ErrModelNotConfigured
			}
			cfg := set.PilotConfig().Normalize()
			key := ""
			if k, err := modelAPIKey(ctx, cfg.KeyName()); err == nil {
				key = k
			} else if !cfg.KeyOptional() {
				return "", err
			}
			text, us, err := pilot.CompleteText(ctx, cfg, key, http.DefaultClient, system, user)
			if err == nil && usage != nil {
				usage.Record(time.Now(), cfg, us)
			}
			return text, err
		},
	}
	return s
}

func (s *skillCheckService) uiHooks() *ui.SkillCheck {
	if s == nil {
		return nil
	}
	return &ui.SkillCheck{
		Last: func() skills.CheckReport {
			if s.store != nil {
				return s.store.Last()
			}
			return skills.CheckReport{}
		},
		Run: func(ctx context.Context, onItem func(skills.SkillCheckItem)) (skills.CheckReport, error) {
			s.mu.Lock()
			if s.running {
				s.mu.Unlock()
				return skills.CheckReport{}, errSkillCheckBusy
			}
			s.running = true
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				s.running = false
				s.mu.Unlock()
			}()
			s.checker.Locale = string(i18n.Locale())
			rep, err := s.checker.Run(ctx, s.lib, onItem)
			if err != nil {
				return rep, err
			}
			if s.store != nil {
				_ = s.store.Save(rep)
			}
			return rep, nil
		},
	}
}

var errSkillCheckBusy = errors.New("skill check already running")