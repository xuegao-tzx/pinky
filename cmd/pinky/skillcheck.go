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
	env     *skills.EnvStore
	checker skills.Checker
	usage   *pilot.Usage
	askCfg  func() (ui.Settings, bool)

	mu      sync.Mutex
	running bool
}

func attachSkillEnv(lib *skills.Library, dataDir string, log *slog.Logger) *skills.EnvStore {
	if lib == nil {
		return nil
	}
	env, err := skills.OpenEnvStore(filepath.Join(dataDir, "skill-env.json"))
	if err != nil && log != nil {
		log.Warn("skill env store", "err", err)
	}
	lib.SetEnvStore(env)
	return env
}

func openSkillCheck(lib *skills.Library, dataDir string, usage *pilot.Usage, askCfg func() (ui.Settings, bool), log *slog.Logger) *skillCheckService {
	if lib == nil {
		return nil
	}
	st, err := skills.OpenCheckStore(filepath.Join(dataDir, "skill-check.json"))
	if err != nil && log != nil {
		log.Warn("skill check store", "err", err)
	}
	env := attachSkillEnv(lib, dataDir, log)
	s := &skillCheckService{lib: lib, store: st, env: env, usage: usage, askCfg: askCfg}
	s.checker = skills.Checker{Env: env}
	s.checker.Complete = s.completeText
	return s
}

func (s *skillCheckService) completeText(ctx context.Context, system, user string) (string, error) {
	if s.askCfg == nil {
		return "", errors.New("skills: model not configured")
	}
	set, ok := s.askCfg()
	if !ok || !set.AskPinky {
		return "", errors.New("skills: model not configured")
	}
	cfg := set.PilotConfig().Normalize()
	if strings.TrimSpace(cfg.Model) == "" {
		return "", errors.New("skills: model not configured")
	}
	key := ""
	if k, err := modelAPIKey(ctx, cfg.KeyName()); err == nil {
		key = k
	} else if !cfg.KeyOptional() {
		return "", err
	}
	text, us, err := pilot.CompleteText(ctx, cfg, key, http.DefaultClient, system, user)
	if err == nil && s.usage != nil {
		s.usage.Record(time.Now(), cfg, us)
	}
	return text, err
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
		Run: s.runAll,
		RunOne: func(ctx context.Context, id string) (skills.SkillCheckItem, error) {
			return s.runOne(ctx, id)
		},
		SetEnv: func(skillID, name, value string) error {
			if s.env == nil {
				return errors.New("skills: env store unavailable")
			}
			return s.env.Set(skillID, name, value)
		},
		RunPipInstall: func(ctx context.Context, pkg string) error {
			return skills.RunPipInstall(ctx, pkg)
		},
		PythonHint: skills.PythonInstallHint,
		PipCommand: skills.PipInstallCommand,
	}
}

func (s *skillCheckService) runAll(ctx context.Context, onItem func(skills.SkillCheckItem)) (skills.CheckReport, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return skills.CheckReport{}, skills.ErrCheckBusy
	}
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	s.checker.Locale = string(i18n.Locale())
	s.checker.UseModel = s.modelOK()
	rep, err := s.checker.Run(ctx, s.lib, onItem)
	if err != nil {
		return rep, err
	}
	if s.store != nil {
		_ = s.store.Save(rep)
	}
	return rep, nil
}

func (s *skillCheckService) runOne(ctx context.Context, id string) (skills.SkillCheckItem, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return skills.SkillCheckItem{}, skills.ErrCheckBusy
	}
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	s.checker.Locale = string(i18n.Locale())
	s.checker.UseModel = s.modelOK()
	item, err := s.checker.CheckOne(ctx, s.lib, id)
	if err != nil {
		return item, err
	}
	if s.store != nil {
		rep := s.store.Last()
		rep.At = time.Now().UTC()
		found := false
		for i := range rep.Items {
			if rep.Items[i].ID == id {
				rep.Items[i] = item
				found = true
				break
			}
		}
		if !found {
			rep.Items = append(rep.Items, item)
		}
		rep.Summary = skills.SummarizeCheck(rep.Items, s.checker.Locale)
		_ = s.store.Save(rep)
	}
	return item, nil
}

func (s *skillCheckService) modelOK() bool {
	if s.askCfg == nil {
		return false
	}
	set, ok := s.askCfg()
	return ok && set.AskPinky && strings.TrimSpace(set.PilotConfig().Normalize().Model) != ""
}
