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
	global  *skills.GlobalEnvStore
	sources *skills.EnvSources
	checker skills.Checker
	usage   *pilot.Usage
	askCfg  func() (ui.Settings, bool)
	data    string

	mu         sync.Mutex
	runningAll bool
	runningOne map[string]bool
}

func attachSkillEnv(lib *skills.Library, dataDir string, log *slog.Logger) (*skills.EnvStore, *skills.GlobalEnvStore, *skills.EnvSources) {
	if lib == nil {
		return nil, nil, nil
	}
	env, err := skills.OpenEnvStore(filepath.Join(dataDir, "skill-env.json"))
	if err != nil && log != nil {
		log.Warn("skill env store", "err", err)
	}
	global, err := skills.OpenGlobalEnvStore(filepath.Join(dataDir, "skill-global-env.json"))
	if err != nil && log != nil {
		log.Warn("skill global env store", "err", err)
	}
	src := skills.NewEnvSources(env, global)
	lib.SetEnvStore(env)
	lib.SetGlobalEnvStore(global)
	lib.SetEnvSources(src)
	return env, global, src
}

func openSkillCheck(lib *skills.Library, dataDir string, usage *pilot.Usage, askCfg func() (ui.Settings, bool), log *slog.Logger) *skillCheckService {
	if lib == nil {
		return nil
	}
	skills.SetPythonDataDir(dataDir)
	st, err := skills.OpenCheckStore(filepath.Join(dataDir, "skill-check.json"))
	if err != nil && log != nil {
		log.Warn("skill check store", "err", err)
	}
	env, global, src := attachSkillEnv(lib, dataDir, log)
	s := &skillCheckService{lib: lib, store: st, env: env, global: global, sources: src, usage: usage, askCfg: askCfg, data: dataDir}
	s.checker = skills.Checker{Env: env, Sources: src}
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
	exec := &skills.RepairExecutor{Sources: s.sources, Global: s.global, PerSkill: s.env}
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
		GlobalEnvNames: func() []string {
			if s.global == nil {
				return nil
			}
			return s.global.Names()
		},
		GlobalEnvGet: func(name string) string {
			if s.global == nil {
				return ""
			}
			return s.global.Get(name)
		},
		GlobalEnvSet: func(name, value string) error {
			if s.global == nil {
				return errors.New("skills: global env store unavailable")
			}
			return s.global.Set(name, value)
		},
		GlobalEnvDelete: func(name string) error {
			if s.global == nil {
				return errors.New("skills: global env store unavailable")
			}
			return s.global.Delete(name)
		},
		HostEnvPresent: func(name string) bool {
			if s.sources == nil {
				return false
			}
			return s.sources.HostHas(name)
		},
		ModelConfigured: s.modelOK,
		RepairChat: func(ctx context.Context, history []ui.SkillRepairChatLine) (string, []skills.RepairAction, error) {
			if !s.modelOK() {
				return "", nil, errors.New("skills: model not configured")
			}
			rep := skills.CheckReport{}
			if s.store != nil {
				rep = s.store.Last()
			}
			var b strings.Builder
			b.WriteString(skills.RepairSystemPrompt(string(i18n.Locale())))
			b.WriteString("\n\nCurrent readiness report:\n")
			b.WriteString(skills.RedactReportForChat(rep))
			b.WriteString("\n\nConversation:\n")
			for _, line := range history {
				b.WriteString(line.Role)
				b.WriteString(": ")
				b.WriteString(line.Text)
				b.WriteString("\n")
			}
			text, err := s.completeText(ctx, skills.RepairSystemPrompt(string(i18n.Locale())), b.String())
			if err != nil {
				return "", nil, err
			}
			prose := text
			actions, _ := skills.ParseRepairActions(text)
			if i := strings.Index(text, "```"); i >= 0 {
				prose = strings.TrimSpace(text[:i])
			}
			_ = exec
			return prose, actions, nil
		},
		ApplyRepair: func(a skills.RepairAction) error {
			return exec.Apply(a)
		},
		RunPipInstall: func(ctx context.Context, skillID, pkg string) error {
			if pkg == "requirements.txt" {
				if s.lib == nil {
					return errors.New("skills: library unavailable")
				}
				dir, err := s.lib.Dir(skillID)
				if err != nil {
					return err
				}
				return skills.RunPipInstallRequirements(ctx, skillID, dir)
			}
			return skills.RunPipInstall(ctx, pkg)
		},
		SkillEnvNames: func(skillID string) []string {
			if s.env == nil {
				return nil
			}
			return s.env.Names(skillID)
		},
		SkillEnvDelete: func(skillID, name string) error {
			if s.env == nil {
				return errors.New("skills: env store unavailable")
			}
			return s.env.Delete(skillID, name)
		},
		PythonHint: skills.PythonInstallHint,
		PipCommand: skills.PipInstallCommand,
	}
}

func (s *skillCheckService) runAll(ctx context.Context, onItem func(skills.SkillCheckItem)) (skills.CheckReport, error) {
	s.mu.Lock()
	if s.runningAll || len(s.runningOne) > 0 {
		s.mu.Unlock()
		return skills.CheckReport{}, skills.ErrCheckBusy
	}
	s.runningAll = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.runningAll = false
		s.mu.Unlock()
	}()
	chk := s.checkerForRun()
	enabled := 0
	if s.lib != nil {
		for _, sk := range s.lib.List() {
			if sk.Enabled {
				enabled++
			}
		}
	}
	skills.LogEnvSources(s.sources)
	skills.LogSkillCheckStart("all", chk.UseModel, enabled)
	rep, err := chk.Run(ctx, s.lib, onItem)
	skills.LogSkillCheckEnd("all", rep, err)
	if err != nil {
		return rep, err
	}
	if s.store != nil {
		_ = s.store.Save(rep)
	}
	return rep, nil
}

func (s *skillCheckService) checkerForRun() skills.Checker {
	chk := s.checker
	chk.Locale = string(i18n.Locale())
	chk.UseModel = s.modelOK()
	chk.Autofix = strings.TrimSpace(s.data) != ""
	return chk
}

func (s *skillCheckService) runOne(ctx context.Context, id string) (skills.SkillCheckItem, error) {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	if s.runningAll {
		s.mu.Unlock()
		return skills.SkillCheckItem{}, skills.ErrCheckBusy
	}
	if s.runningOne == nil {
		s.runningOne = map[string]bool{}
	}
	if s.runningOne[id] {
		s.mu.Unlock()
		return skills.SkillCheckItem{}, skills.ErrCheckBusy
	}
	s.runningOne[id] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.runningOne, id)
		s.mu.Unlock()
	}()
	chk := s.checkerForRun()
	skills.LogEnvSources(s.sources)
	skills.LogSkillCheckStart("one:"+id, chk.UseModel, 1)
	item, err := chk.CheckSkill(ctx, s.lib, id)
	rep := skills.CheckReport{Model: "skipped"}
	if chk.UseModel {
		rep.Model = "used"
	}
	if err == nil {
		rep.Items = []skills.SkillCheckItem{item}
		rep.Summary = item.Summary
	}
	skills.LogSkillCheckEnd("one:"+id, rep, err)
	if err != nil {
		return item, err
	}
	if s.store != nil {
		_ = s.store.UpsertItem(item, chk.Locale)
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
