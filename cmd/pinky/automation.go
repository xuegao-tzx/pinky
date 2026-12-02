package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/DIYgod/pinky/internal/approutes"
	"github.com/DIYgod/pinky/internal/dingtalk"
	"github.com/DIYgod/pinky/internal/deskweb"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/gitlabhook"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/pilot"
	"github.com/DIYgod/pinky/internal/reportmodel"
	"github.com/DIYgod/pinky/internal/reports"
	"github.com/DIYgod/pinky/internal/secret"
	"github.com/DIYgod/pinky/internal/skills"
	"github.com/DIYgod/pinky/ui"
	"github.com/egoist/mygo/i18n"
)

// automation is the skills library, app routes and embedded browser for
// one process.
type automation struct {
	Skills     *skills.Library
	Routes     *approutes.Catalog
	Web        *deskweb.Session
	Reports    *reports.Store
	Projects   *gitlabhook.Projects
	Hook       *gitlabhook.Handler
	Dingtalk   *dingtalk.Store
	DingBot    *dingtalk.Handler
	DingStream *dingtalk.Stream
	Runner     *gitlabhook.Runner
	skillCheck *skillCheckService
	dataDir     string
	remoteBase  func() string
	uiSnap      *ui.Automation
}

func (a *automation) mcp() mcp.Automation {
	if a == nil {
		return mcp.Automation{}
	}
	return mcp.Automation{Skills: a.Skills, Routes: a.Routes, Web: a.Web, Review: a.mcpReview()}
}

func (a *automation) Close() {
	if a == nil {
		return
	}
	if a.DingStream != nil {
		a.DingStream.Close()
	}
	if a.Web != nil {
		a.Web.Close()
	}
}

// ReloadFromDisk reopens automation data files after a backup import.
func (a *automation) ReloadFromDisk(rg *runningGateway, log *slog.Logger) {
	if a == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	lib, err := skills.Open(filepath.Join(a.dataDir, "skills.json"))
	if err != nil {
		log.Warn("skills reload", "err", err)
	} else {
		a.Skills = lib
		skills.SetLogger(log)
		skills.SetPythonDataDir(a.dataDir)
		attachSkillEnv(a.Skills, a.dataDir, log)
	}
	routes, err := approutes.Open(filepath.Join(rg.Dirs.Config, "app-routes.yaml"))
	if err != nil {
		log.Warn("app routes reload", "err", err)
	} else {
		a.Routes = routes
	}
	projects, err := gitlabhook.Open(filepath.Join(a.dataDir, "automation-cr.json"))
	if err != nil {
		log.Warn("automation cr reload", "err", err)
	} else {
		a.Projects = projects
		if a.Hook != nil {
			a.Hook.Projects = projects
		}
	}
	if a.Runner != nil {
		a.Runner.Skills = a.Skills
		a.Runner.Routes = a.Routes
		a.Runner.Projects = a.Projects
	}
	if rg != nil && rg.MCP != nil {
		rg.MCP.SetAutomation(a.mcp())
	}
	a.reloadDingTalk(log)
	a.refreshUISnap()
}

func (a *automation) refreshUISnap() {
	if a == nil {
		return
	}
	if a.uiSnap == nil {
		a.uiSnap = &ui.Automation{}
	}
	a.uiSnap.Skills = a.Skills
	a.uiSnap.Routes = a.Routes
	a.uiSnap.Web = a.Web
	a.uiSnap.Review = a.Projects
	if a.skillCheck != nil {
		a.uiSnap.SkillCheck = a.skillCheck.uiHooks()
	}
	if a.Dingtalk != nil {
		a.uiSnap.DingTalk = dingTalkUI(a)
	}
}

func (a *automation) reloadDingTalk(log *slog.Logger) {
	if a == nil || a.Dingtalk == nil {
		return
	}
	st, err := dingtalk.Open(filepath.Join(a.dataDir, "dingtalk-bot.json"))
	if err != nil {
		if log != nil {
			log.Warn("dingtalk reload", "err", err)
		}
		return
	}
	a.Dingtalk = st
	if a.DingBot != nil {
		a.DingBot.Store = st
	}
	if a.DingStream != nil {
		a.DingStream.Apply(st.Get())
	}
}

func (a *automation) ui() *ui.Automation {
	if a == nil {
		return nil
	}
	a.refreshUISnap()
	return a.uiSnap
}

// openAutomation loads the folders under the gateway's data directory.
func openAutomation(rg *runningGateway, log *slog.Logger) *automation {
	data := rg.DataDir
	lib, err := skills.Open(filepath.Join(data, "skills.json"))
	if err != nil {
		log.Warn("skills", "err", err)
		lib, _ = skills.Open("")
	}
	skills.SetLogger(log)
	skills.SetPythonDataDir(data)
	attachSkillEnv(lib, data, log)
	routes, err := approutes.Open(filepath.Join(rg.Dirs.Config, "app-routes.yaml"))
	if err != nil {
		log.Warn("app routes", "err", err)
		routes, _ = approutes.Open("")
	}
	web, err := deskweb.Open(filepath.Join(data, "webview"))
	if err != nil {
		log.Warn("browser", "err", err)
		web, _ = deskweb.Open("")
	}
	rep, err := reports.Open(filepath.Join(data, "reports"))
	if err != nil {
		log.Warn("reports", "err", err)
		rep, _ = reports.Open("")
	}
	projects, err := gitlabhook.Open(filepath.Join(data, "automation-cr.json"))
	if err != nil {
		log.Warn("automation cr", "err", err)
		projects, _ = gitlabhook.Open("")
	}
	hook := &gitlabhook.Handler{Projects: projects, Log: log}
	dtStore, dtHandler := openDingTalk(data, log)
	dtStream := dingtalk.NewStream(dtHandler, log)
	a := &automation{Skills: lib, Routes: routes, Web: web, Reports: rep, Projects: projects, Hook: hook, Dingtalk: dtStore, DingBot: dtHandler, DingStream: dtStream, dataDir: data}
	a.remoteBase = func() string { return rg.Remote.LocalBase() }
	dtStream.Apply(dtStore.Get())
	rg.MCP.SetAutomation(a.mcp())
	rg.MCP.SetReports(rep, func() string { return rg.Remote.LocalBase() })
	rg.G.SetReports(rep, func() string { return rg.Remote.LocalBase() })
	rg.Remote.SetSide(rep, hooksMux{gitlab: hook, ding: dtHandler})
	return a
}

// WireSkillCheck connects the Settings › Automation skill self-check to Ask Pinky.
func (a *automation) WireSkillCheck(usage *pilot.Usage, ask func() (ui.Settings, bool), log *slog.Logger) {
	if a == nil {
		return
	}
	a.skillCheck = openSkillCheck(a.Skills, a.dataDir, usage, ask, log)
	a.refreshUISnap()
}

// modelAPIKey reads an Ask Pinky model API key from the keychain.
func modelAPIKey(ctx context.Context, name string) (string, error) {
	return secret.Get(ctx, secret.System(), secret.ModelKeyAccount(name))
}

func mrClassifyComplete(askCfg func() (ui.Settings, bool)) gitlabhook.TextComplete {
	return func(ctx context.Context, system, user string) (string, error) {
		set, ok := askCfg()
		if !ok || !set.AskPinky {
			return "", errors.New("gitlabhook: model not configured")
		}
		cfg := set.PilotConfig().Normalize()
		if strings.TrimSpace(cfg.Model) == "" {
			return "", errors.New("gitlabhook: model not configured")
		}
		key := ""
		if k, err := modelAPIKey(ctx, cfg.KeyName()); err == nil {
			key = k
		} else if !cfg.KeyOptional() {
			return "", err
		}
		text, _, err := pilot.CompleteText(ctx, cfg, key, http.DefaultClient, system, user)
		return text, err
	}
}

// WireReportHTML connects Ask Pinky's one-shot HTML report generator to the store.
// The GUI app and the background daemon must both call this.
func WireReportHTML(rep *reports.Store, askCfg func() (pilot.Config, bool), key func(context.Context, string) (string, error), log *slog.Logger) {
	if rep == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	rep.SetLog(log)
	rep.SetLocale(func() string { return string(i18n.Locale()) })
	rep.SetHTMLRenderer(&reportmodel.ModelHTML{
		Config: askCfg,
		Key:    key,
		Locale: func() string { return string(i18n.Locale()) },
		HTTP:   http.DefaultClient,
		Log:    log,
	})
}

// useAgent runs GitLab merge requests on the in-app model.
func (a *automation) useAgent(tasks mcp.Tasks, phone func() string, phones func() []gitlabhook.Handset, origin func() string, complete gitlabhook.TextComplete) {
	if a == nil || a.Hook == nil {
		return
	}
	a.Runner = &gitlabhook.Runner{
		Tasks: tasks, Skills: a.Skills, Routes: a.Routes, Reports: a.Reports, Projects: a.Projects,
		Phone: phone, Phones: phones, Origin: origin, Complete: complete,
		WorkRoot: func() string { return filepath.Join(a.dataDir, "mr-checkout") },
		Locale:   func() string { return string(i18n.Locale()) },
		Log:      slog.Default(),
	}
	a.Hook.Process = a.Runner.Handle
}

// startDaemonPilot lets remote agents hand tasks to the configured model
// while the window is closed. Approvals are off, so the window is not
// required to answer them.
func startDaemonPilot(rg *runningGateway, auto *automation, s ui.Settings) *pilot.Runner {
	ask := pilot.New(pilot.Options{
		Server:  rg.MCP,
		Version: version,
		Key: func(ctx context.Context, name string) (string, error) {
			return secret.Get(ctx, secret.System(), secret.ModelKeyAccount(name))
		},
		Describe: ui.DescribePilot,
		SkillPrompt: func() string {
			if auto == nil || auto.Skills == nil {
				return ""
			}
			return auto.Skills.Prompt()
		},
		RoutePrompt: func() string {
			if auto == nil || auto.Routes == nil {
				return ""
			}
			return auto.Routes.Prompt()
		},
	})
	cfg := s
	tasks := ask.ForAgents(func() (pilot.Config, bool) {
		return cfg.PilotConfig(), cfg.AskPinky
	})
	rg.MCP.SetTasks(tasks)
	if auto != nil {
		WireReportHTML(auto.Reports, func() (pilot.Config, bool) {
			return cfg.PilotConfig(), cfg.AskPinky
		}, modelAPIKey, slog.Default())
	}
	auto.useAgent(tasks, func() string { return onePhone(rg.G) }, func() []gitlabhook.Handset { return handsets(rg.G) }, func() string {
		base := ""
		if auto != nil && auto.Projects != nil {
			base = auto.Projects.PublicBase()
		}
		return gitlabhook.Origin(base, remoteAddr(s))
	}, mrClassifyComplete(func() (ui.Settings, bool) { return cfg, cfg.AskPinky }))
	return ask
}

// handsets lists every phone, online when a task can use it. A locked
// phone still counts: Pinky can unlock it with the saved PIN.
func handsets(g *gateway.Gateway) []gitlabhook.Handset {
	if g == nil {
		return nil
	}
	var out []gitlabhook.Handset
	for _, d := range g.Devices() {
		h := gitlabhook.Handset{ID: d.Info.ID, Name: d.Info.Name}
		switch d.Status {
		case gateway.DeviceOffline, gateway.DeviceConnecting, gateway.DeviceNeedsSetup:
		default:
			h.Online = true
		}
		out = append(out, h)
	}
	return out
}

// onePhone is a connected phone's id, or "" when none or several are online.
func onePhone(g *gateway.Gateway) string {
	if g == nil {
		return ""
	}
	var id string
	n := 0
	for _, d := range g.Devices() {
		switch d.Status {
		case gateway.DeviceOffline, gateway.DeviceConnecting, gateway.DeviceNeedsSetup:
			continue
		}
		id = d.Info.ID
		n++
	}
	if n == 1 {
		return id
	}
	if n > 1 {
		return id
	}
	return ""
}
