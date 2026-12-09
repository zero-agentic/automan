package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo"

	"github.com/zero-agentic/automan"
	"github.com/zero-agentic/automan/apps/desktop/ui"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/egress"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
	"github.com/zero-agentic/automan/internal/update"
)

// runApp runs the desktop app: the gateway, the socket agents connect to,
// and the client, in one process. Approvals are answered only here.
func runApp(args []string) error {
	fs := flag.NewFlagSet("automan", flag.ContinueOnError)
	var c gatewayConfig
	c.flags(fs)
	theme := fs.String("theme", "", `"light" or "dark"; empty follows the system`)
	background := fs.Bool("background", false, "start in the menu bar without a window; it opens when something needs you")
	verbose := fs.Bool("verbose", false, "log debug messages")
	if err := fs.Parse(args); err != nil {
		return flagError(err)
	}
	// Opened from its icon, Automan has no terminal for its errors: say in a
	// dialog why it could not start. Started in the background, an agent's
	// `automan mcp` reads them from the log.
	var logPath string
	failed := func(err error) error {
		if !*background {
			showStartError(err, logPath)
		}
		return err
	}
	dirs, err := api.DefaultDirs()
	if err != nil {
		return failed(err)
	}
	if err := dirs.Ensure(); err != nil {
		return failed(err)
	}
	logPath = filepath.Join(dirs.Data, "automan.log")
	logFile, err := openLog(logPath)
	if err != nil {
		return failed(err)
	}
	defer logFile.Close()
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	c.Log = slog.New(slog.NewTextHandler(logWriter{file: logFile, console: os.Stderr}, &slog.HandlerOptions{Level: level}))
	secret.SetLogger(c.Log)
	crashes := captureCrashes(dirs, "app", c.Log)
	// Not a plain Stop: a panic runs deferred calls, and a Stop removed the
	// crash file before the runtime wrote the panic to it.
	defer func() { crashes.Exit(recover()) }()
	c.Crashes = crashes
	// In a packaged app, MyGo's App.Run sends crashes to its own crash.log
	// (MyGo 0.11): take them back once MyGo is ready, whichever App.Run
	// runs (ui.Run, or showStartError's), before anything of ui's.
	mygo.App.WhenReady(crashes.Reclaim)
	// Opened by the person, Automan may be started by agents again
	// (quitmark.go), even when another Automan shows its window instead.
	appStarted(dirs, *background, c.Fake, c.Log)

	settingsPath := filepath.Join(dirs.Config, "settings.json")
	settings := loadSettings(settingsPath, c.Log)
	applyProxy(settings, c.Log)
	var unlock pinSource
	unlock.on.Store(settings.UnlockFromComputer)
	c.PIN, c.UnlockWindowPIN, c.UnlockPIN = unlock.pin, unlock.windowPIN, unlock.fullAccessPIN
	// Set when `automan daemon` takes this app's place (below); it starts
	// once the gateway here has let go of the socket.
	var daemon func()
	defer func() {
		if daemon != nil {
			daemon()
		}
	}()
	rg, err := startGateway(c)
	if running := (*api.RunningError)(nil); errors.As(err, &running) {
		// An agent's `automan daemon`, or another Automan window.
		rg, err = takeOver(c, dirs, *background, startGateway)
		if errors.Is(err, errShownOther) {
			c.Log.Info("Automan is already open: showed its window")
			return nil
		}
	}
	if err != nil {
		return failed(err)
	}
	// Once the gateway has closed (deferred calls run last to first).
	var stopADB atomic.Bool
	stopADB.Store(settings.StopADBOnQuit)
	var restarting bool
	defer func() { stopADBAtQuit(stopADB.Load(), c.Fake, restarting, c.Log) }()
	defer rg.Close()
	rg.srv.Kind = api.KindApp
	// Opening Automan again shows this window (takeOver), once the client
	// is there to show it.
	var show atomic.Pointer[func()]
	rg.srv.Show = func() {
		if f := show.Load(); f != nil {
			(*f)()
		}
	}
	unlock.names = rg.G
	startSettings(rg, settings, c.Log)
	upd := newUpdater(dirs, c.Log)
	swapped := startedUpdate(upd, c.Log)
	go upd.Where() // codesign takes a moment; look while the window opens

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tel := startTelemetry(ctx, rg, crashes, settings, "app", c.Fake, c.Log)
	defer tel.Close()
	// `automan quit` quits the app as its menu would.
	rg.srv.Quit = func() { mygo.App.Quit() }

	// Ask Automan: Automan's own agent, a client of the same MCP server as
	// any agent. Its API keys stay in the keychain until a task starts;
	// the notes the person keeps for it are this computer's own.
	memories, err := operator.OpenMemories(filepath.Join(dirs.Data, "memory.json"))
	if err != nil {
		c.Log.Error("memory", "err", err)
		memories, _ = operator.OpenMemories("")
	}
	templates, err := operator.OpenTemplates(filepath.Join(dirs.Data, "templates.json"))
	if err != nil {
		c.Log.Error("templates", "err", err)
		templates, _ = operator.OpenTemplates("")
	}
	// The model providers of Settings › Providers, and the ones tasks go
	// through: those Automan knows and those the person added.
	catalog := providers.NewModels()
	provs, err := models.Open(filepath.Join(dirs.Config, "providers.json"), catalog)
	if err != nil {
		c.Log.Error("providers", "err", err)
	}
	// The window redraws when a conversation changes, once it is there.
	var redraw atomic.Pointer[func()]
	ask := operator.New(operator.Options{
		Server: rg.MCP,
		Notify: func() {
			if f := redraw.Load(); f != nil {
				(*f)()
			}
		},
		Streamed: func() {
			if f := redraw.Load(); f != nil {
				(*f)()
			}
		},
		Version: version,
		Key: func(ctx context.Context, name string) (string, error) {
			return secret.Get(ctx, secret.System(), secret.ModelKeyAccount(name))
		},
		// An agent definition's model of a provider (provider/model).
		Model: func(ref string) (ai.Model, bool) {
			return provs.List().Resolve(models.ParseRef(ref))
		},
		// What the person said of the models they typed in.
		Resolve:  provs.Describe,
		Describe: ui.DescribePilot,
		// Each task keeps a transcript of its conversation here, on this
		// computer only.
		TranscriptDir: filepath.Join(dirs.Data, "transcripts"),
		// A task that was cut off when Automan closed is Interrupted in
		// Activity too, and a transcript goes with its tasks.
		Tasks: rg.G,
		// What it used, by day, service and model, on this computer only.
		Usage:    runtime.OpenUsageLog(filepath.Join(dirs.Data, "model-usage.json"), catalog),
		Memories: memories,
		// The agents the person defined, for Ask Automan to run.
		Definitions: operator.OpenDefinitions(filepath.Join(dirs.Data, "agents")),
		Skills:      operator.OpenSkills(filepath.Join(dirs.Data, "skills")),
		// Batch tasks: the person's tables and templates, each job's file, and the
		// phones they run on.
		Datasets:  dataset.Open(filepath.Join(dirs.Data, "datasets")),
		Templates: templates,
		JobsDir:   filepath.Join(dirs.Data, "jobs"),
		Phones:    rg.G,
		// The OpenAI-compatible models that call tools only through the
		// Responses API, as their services said.
		Learned: ai.OpenLearned(filepath.Join(dirs.Data, "model-learned.json")),
		Models:  catalog,
		Blocked: func(a screen.App) bool {
			_, blocked := rg.Policy.Blocked(a)
			return blocked
		},
		// A job's group of phones, and what a row nobody watched left
		// unanswered.
		ResolveGroup: rg.G.ResolveGroup,
		Unanswered: func(taskID string) (operator.Unanswered, bool) {
			u, ok := rg.G.Unanswered(taskID)
			return operator.Unanswered(u), ok
		},
		// What the person is asked of a conversation, as a question with no
		// phone; and Automan's own folders, which its file tools never
		// write into.
		Ask:     rg.G.AskDesk,
		OwnDirs: []string{dirs.Data, dirs.Config},
		// The desk's conversations work in folders of their own here.
		DeskDir: filepath.Join(dirs.Data, "desk"),
	})
	defer ask.Close()
	// Held rows of the person's tasks show on the approvals page too.
	if rg.Mirror != nil {
		rg.Mirror.Approvals.SetHeld(webHeld{r: ask, phones: rg.G})
	}
	// Agents may hand Automan's own agent a whole task (phone_task_run),
	// with the model and limits of Ask Automan, while this window is open
	// for the person to follow it.
	var askCfg atomic.Pointer[ui.Settings]
	// A copy: the client changes settings on its own thread.
	first := settings
	askCfg.Store(&first)
	rg.MCP.SetTasks(ask.ForAgents(func() (operator.Config, bool) {
		s := askCfg.Load()
		return s.PilotConfig(provs.List()), s.AskAutoman
	}))
	defer rg.MCP.SetTasks(nil)
	// Agents come in only now: an agent that comes as Automan starts would
	// be told before SetTasks that tasks run only while the window is open.
	go func() {
		if err := rg.Serve(ctx); err != nil && ctx.Err() == nil {
			c.Log.Error("agent socket stopped", "err", err)
		}
	}()

	// Agents' copies of Automan's skill follow this version.
	go refreshSkills(c.Log)
	gatewaySettings(&settings, rg)
	// Ask Automan's scheduled tasks; they run while the app runs.
	schedules, err := schedule.Open(filepath.Join(dirs.Data, "schedules.json"))
	if err != nil {
		c.Log.Warn("open the scheduled tasks", "err", err)
	}
	// Whether the person quits Automan, or the system or a signal makes it
	// quit (quitmark.go). MyGo quits on SIGINT and SIGTERM as from the
	// menu; this channel hears them too.
	var quit quitIntent
	quit.watch()
	signals := make(chan os.Signal, 1)
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		if !signal.Ignored(s) { // as MyGo does
			signal.Notify(signals, s)
		}
	}
	defer signal.Stop(signals)
	ready := false
	err = ui.Run(clientAPI(rg, tel, c.Fake), ui.Options{
		Providers:  provs,
		BindShow:   func(f func()) { show.Store(&f) },
		BindRedraw: func(f func()) { redraw.Store(&f) },
		Version:    version,
		Theme:      *theme,
		Hidden:     *background,
		Settings:   &settings,
		// The client's own lines, as the app's log: what the person's
		// feedback carries.
		Log:       c.Log,
		Pilot:     ask,
		Schedules: schedules,
		OnSettings: func(old, s ui.Settings) {
			askCfg.Store(&s)
			// Before applySettings ends the unlock windows: one the person
			// confirms meanwhile must not open after (pinSource.windowPIN).
			unlock.on.Store(s.UnlockFromComputer)
			if s.ProxyMode != old.ProxyMode || s.ProxyURL != old.ProxyURL {
				applyProxy(s, c.Log)
			}
			applySettings(rg, old, s, c.Log)
			applyTelemetry(tel, s)
			stopADB.Store(s.StopADBOnQuit)
			if err := saveSettings(settingsPath, s); err != nil {
				c.Log.Warn("save settings", "err", err)
			}
		},
		GatewaySettings: func(since int) (ui.Settings, int, bool) { return policySettings(rg, since) },
		AgentToken:      rg.srv.Token,
		NewAgentToken:   rg.NewToken,
		Telemetry:       tel,
		Updates:         upd,
		Changelog:       automan.Changelog,
		AgentSetup:      agentSetup(dirs),
		// For phones that refuse installs over USB.
		CompanionAPK:  bundledCompanion,
		RemoteTailnet: remoteTailnet,
		WebMirror:     rg.Mirror,
		WebApprovals:  webApprovals(rg),
		// What's new in the app's language.
		ChangelogTranslations: automan.ChangelogTranslations,
		// The window is up: an update that just swapped this version in
		// can drop the old one.
		OnReady: func(*mygo.Window) {
			ready = true
			if err := swapped.Confirm(); err != nil {
				c.Log.Warn("update: confirm", "err", err)
			}
			quit.earlySignal(signals, mygo.App.Quit)
		},
	})
	if err != nil && *background && !ready {
		// No display after all, or the app's libraries are missing. The
		// gateway was up for a moment, though, and answered the agent whose
		// `automan mcp` started this app: too late for the shim to start the
		// daemon instead (launchGateway). So the app leaves the daemon
		// behind, and the restart marker keeps the agent's session, as it
		// does when the app takes over from a daemon (takeOver).
		c.Log.Warn("Automan cannot show itself here; automan daemon takes its place", "err", err)
		upd.MarkRestart()
		daemon = func() {
			mode := daemonMode
			if c.Fake {
				mode = fakeMode
			}
			if _, err := startDaemon(dirs, mode); err != nil {
				c.Log.Error("start automan daemon", "err", err)
				update.RestartDone(filepath.Dir(upd.StatePath))
			}
		}
	}
	// Read after MarkRestart above, so a handover keeps adb for the daemon.
	restarting = update.Restarting(dirs.Config)
	select {
	case <-signals:
		quit.signalled()
	default:
	}
	// Before the gateway closes, so no new shim starts Automan meanwhile.
	afterQuit(dirs, &quit, restarting, c.Fake, err, c.Log)
	return err
}

// logWriter writes every line to the log file and to the console. The file
// comes first, and the console's errors are ignored: on Windows the app is
// a GUI program, so started without a console (from the Start menu) its
// standard error is an invalid handle. io.MultiWriter stopped at that
// first failure and left the file empty, so the person's Send feedback
// arrived without a log in it.
type logWriter struct {
	file    *os.File
	console io.Writer
}

// Write puts the line in the file and on the console. Only the file's
// errors are reported: the console may be gone, and the file is what
// matters.
func (w logWriter) Write(p []byte) (int, error) {
	n, err := w.file.Write(p)
	_, _ = w.console.Write(p)
	return n, err
}

// openLog opens the app's log for appending, starting over once it passes
// 10 MB.
func openLog(path string) (*os.File, error) {
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	if fi, err := os.Stat(path); err == nil && fi.Size() > 10<<20 {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o600)
}

// loadSettings reads the client's settings, or starts from the defaults.
// What the gateway keeps (the default mode, hiding codes and blocked
// apps) comes from the gateway instead; see gatewaySettings.
func loadSettings(path string, log *slog.Logger) ui.Settings {
	s := ui.DefaultSettings()
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &s); err != nil {
			log.Warn("settings file unreadable; using the defaults", "path", path, "err", err)
			s = ui.DefaultSettings()
		}
	}
	return s
}

func saveSettings(path string, s ui.Settings) error {
	s.BlockedApps = nil // kept in the rules and apps files
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// gatewaySettings fills in what the policy keeps in rules.yaml and
// apps.yaml, which are the source of truth for it.
func gatewaySettings(s *ui.Settings, rg *runningGateway) {
	s.Mode = rg.Policy.Mode()
	s.HideCodes = rg.Policy.HideCodes()
	s.VirtualCredentials = rg.Policy.VirtualCredentials()
	s.PhoneCredentials = rg.Policy.PhoneCredentials()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.BlockedApps = nil
	for _, b := range rg.G.BlockedApps(ctx) {
		name := b.Name
		if name == "" {
			name = b.ID
		}
		s.BlockedApps = append(s.BlockedApps, ui.BlockedApp{Name: name, ID: b.ID, Kind: policy.CategoryLabel(b.Category)})
	}
}

// policySettings is gatewaySettings for Settings to read again after hand
// edits of the rules files, and when phones come online or go: it reads the
// gateway only when the policy's version or the phones online are no longer
// since's, which saves listing the phones' apps every few seconds. The
// list at start is read before Wi-Fi iPhones are online, and missed their
// banking apps until the policy changed.
func policySettings(rg *runningGateway, since int) (ui.Settings, int, bool) {
	v := settingsVersion(rg.Policy.Version(), rg.G.Devices())
	if v == since {
		return ui.Settings{}, v, false
	}
	var s ui.Settings
	gatewaySettings(&s, rg)
	return s, v, true
}

// settingsVersion combines the policy's version with the phones online
// into the version policySettings reports: never -1, Settings' "not read".
func settingsVersion(policyVersion int, devices []gateway.DeviceView) int {
	var ids []string
	for _, d := range devices {
		if d.Info.State == driver.StateOnline {
			ids = append(ids, d.Info.ID)
		}
	}
	sort.Strings(ids)
	h := fnv.New32a()
	fmt.Fprintf(h, "%d\x00%s", policyVersion, strings.Join(ids, "\x00"))
	return int(h.Sum32() >> 1) // never negative, even where int has 32 bits
}

// startSettings applies what the gateway takes from Settings at start:
// recording and its folder, retention, iPhones over Wi-Fi and remote agents.
func startSettings(rg *runningGateway, s ui.Settings, log *slog.Logger) {
	if err := rg.G.SetRecordingsDir(s.RecordingsDir); err != nil {
		log.Warn("settings: recordings folder", "err", err)
	}
	rg.G.SetRecording(s.Record)
	rg.G.SetSmallerRecordings(s.SmallerRecordings)
	rg.G.SetRetention(s.KeepDays)
	rg.G.SetWiFi(s.IOSWiFi)
	if s.RemoteAgents {
		if err := rg.Remote.Set(true, remoteAddr(s)); err != nil {
			log.Warn("settings: remote agents", "err", err)
		}
	}
	if rg.Mirror != nil {
		rg.Mirror.SetControl(s.WebMirrorControl)
	}
	if s.WebMirror && rg.Mirror != nil {
		if err := rg.Mirror.Set(true); err != nil {
			log.Warn("settings: web mirror", "err", err)
		}
	}
	if rg.Mirror != nil {
		rg.Mirror.Approvals.Set(s.WebMirror && s.WebApprovals)
	}
}

// webApprovals is what Settings uses to add phones that answer approvals
// in the browser, nil without a web mirror.
func webApprovals(rg *runningGateway) ui.WebApprovals {
	if rg.Mirror == nil {
		return nil
	}
	return rg.Mirror.Approvals
}

func remoteAddr(s ui.Settings) string {
	if a := strings.TrimSpace(s.RemoteAddr); a != "" {
		return a
	}
	return ui.DefaultRemoteAddr
}

// pinSource hands out saved PINs from the system keychain, which asks the
// person to confirm (Touch ID), and only while Settings › Unlock from this
// computer is on. An unlock in Full access reads the PIN without asking
// (fullAccessPIN).
type pinSource struct {
	on    atomic.Bool
	names interface{ Devices() []gateway.DeviceView }
	store secret.Store // nil: the system keychain
}

// errUnlockOff answers a PIN asked for while Settings › Unlock from this
// computer is off.
var errUnlockOff = errors.New("unlocking from this computer is off in Settings; unlock on the phone")

// pin hands out the phone's PIN for one unlock (gateway's Unlock).
func (p *pinSource) pin(ctx context.Context, deviceID string) (string, error) {
	name, store, err := p.saved(deviceID)
	if err != nil {
		return "", err
	}
	return store.Reveal(ctx, secret.PINAccount(deviceID), "unlock "+name)
}

// windowPIN hands out the phone's PIN for an unlock window of length
// (gateway's OpenUnlockWindow): the prompt names the phone and how long
// Automan may unlock it without asking.
func (p *pinSource) windowPIN(ctx context.Context, deviceID string, length time.Duration) (string, error) {
	name, store, err := p.saved(deviceID)
	if err != nil {
		return "", err
	}
	pin, err := store.Reveal(ctx, secret.PINAccount(deviceID), "unlock "+name+" without asking "+forHours(length))
	if err != nil {
		return "", err
	}
	// Turned off while the person confirmed: no window opens.
	if !p.on.Load() {
		return "", errUnlockOff
	}
	return pin, nil
}

// fullAccessPIN hands out the phone's PIN for one unlock in Full access
// (gateway's Options.UnlockPIN), without asking the person: they chose that
// agents work without them.
func (p *pinSource) fullAccessPIN(ctx context.Context, deviceID string) (string, error) {
	_, store, err := p.saved(deviceID)
	if err != nil {
		return "", err
	}
	return secret.GetPIN(ctx, store, deviceID)
}

// saved returns the phone's name and the store that holds its PIN, without
// asking the person, or why there is no PIN to hand out.
func (p *pinSource) saved(deviceID string) (string, secret.Store, error) {
	if !p.on.Load() {
		return "", nil, errUnlockOff
	}
	name := deviceID
	if p.names != nil {
		for _, d := range p.names.Devices() {
			if d.Info.ID == deviceID && d.Info.Name != "" {
				name = d.Info.Name
			}
		}
	}
	store := p.store
	if store == nil {
		store = secret.System()
	}
	// Without a saved PIN there is nothing to confirm: say so without a
	// Touch ID prompt.
	if !store.Has(secret.PINAccount(deviceID)) {
		return "", nil, fmt.Errorf("no PIN is saved for %s; save it in the phone's settings in Automan: %w", name, secret.ErrNotFound)
	}
	return name, store, nil
}

// forHours says how long an unlock window lasts, for the prompt.
func forHours(d time.Duration) string {
	if h := int(d / time.Hour); h != 1 {
		return fmt.Sprintf("for the next %d hours", h)
	}
	return "for the next hour"
}

// applyProxy routes Automan's requests to the internet as Settings ›
// Advanced › Network proxy says. The error never holds the proxy's URL,
// which may hold a password.
func applyProxy(s ui.Settings, log *slog.Logger) {
	if err := egress.Set(egress.Mode(s.ProxyMode), s.ProxyURL); err != nil {
		log.Warn("settings: network proxy", "mode", s.ProxyMode, "err", err)
	}
}

// applySettings passes what changed in Settings to the gateway.
func applySettings(rg *runningGateway, old, s ui.Settings, log *slog.Logger) {
	warn := func(what string, err error) {
		if err != nil {
			log.Warn("settings: "+what, "err", err)
		}
	}
	if s.RecordingsDir != old.RecordingsDir {
		warn("recordings folder", rg.G.SetRecordingsDir(s.RecordingsDir))
	}
	if s.Record != old.Record {
		rg.G.SetRecording(s.Record)
	}
	if s.SmallerRecordings != old.SmallerRecordings {
		rg.G.SetSmallerRecordings(s.SmallerRecordings)
	}
	if s.KeepDays != old.KeepDays {
		rg.G.SetRetention(s.KeepDays)
	}
	if s.IOSWiFi != old.IOSWiFi {
		rg.G.SetWiFi(s.IOSWiFi)
	}
	if old.UnlockFromComputer && !s.UnlockFromComputer {
		// Unlock without asking ends with it, on every phone.
		rg.G.EndUnlockWindows()
	}
	if rg.Remote != nil && (s.RemoteAgents != old.RemoteAgents || remoteAddr(s) != remoteAddr(old)) {
		warn("remote agents", rg.Remote.Set(s.RemoteAgents, remoteAddr(s)))
	}
	if rg.Mirror != nil && s.WebMirrorControl != old.WebMirrorControl {
		rg.Mirror.SetControl(s.WebMirrorControl)
	}
	if rg.Mirror != nil && s.WebMirror != old.WebMirror {
		warn("web mirror", rg.Mirror.Set(s.WebMirror))
	}
	if rg.Mirror != nil && (s.WebMirror && s.WebApprovals) != (old.WebMirror && old.WebApprovals) {
		// Off, with the switch or the mirror, forgets every phone added.
		rg.Mirror.Approvals.Set(s.WebMirror && s.WebApprovals)
	}
	if s.Mode != old.Mode && s.Mode.Valid() {
		warn("mode", rg.G.SetDefaultMode(s.Mode))
	}
	if s.HideCodes != old.HideCodes {
		warn("hide codes", rg.Policy.SetHideCodes(s.HideCodes))
	}
	if s.VirtualCredentials != old.VirtualCredentials {
		warn("virtual credentials", rg.Policy.SetVirtualCredentials(s.VirtualCredentials))
	}
	if s.PhoneCredentials != old.PhoneCredentials {
		warn("phone credentials", rg.Policy.SetPhoneCredentials(s.PhoneCredentials))
	}
	// Rows by id and name: two apps may share a name (Trust Bank's iPhone
	// app and Trust Wallet's Android app), and unblocking one is not
	// unblocking the other.
	key := func(b ui.BlockedApp) string { return b.ID + "\x00" + b.Name }
	was := map[string]ui.BlockedApp{}
	for _, b := range old.BlockedApps {
		was[key(b)] = b
	}
	now := map[string]bool{}
	for _, b := range s.BlockedApps {
		now[key(b)] = true
		if _, ok := was[key(b)]; !ok {
			warn("block "+b.Name, rg.G.SetAppBlocked(blockedApp(b), true))
		}
	}
	for k, b := range was {
		if !now[k] {
			warn("unblock "+b.Name, rg.G.SetAppBlocked(blockedApp(b), false))
		}
	}
}

// blockedApp is the app a row of Settings › Safety stands for: by its id
// and name when the gateway listed it (a banking app the bundled table
// blocks by bundle id, such as Wise, stays blocked when only its name is
// unblocked), else by what the person typed.
func blockedApp(b ui.BlockedApp) screen.App {
	if b.ID == "" {
		return appFromText(b.Name)
	}
	a := screen.App{ID: b.ID}
	if b.Name != b.ID {
		a.Name = b.Name
	}
	return a
}

// appFromText reads what the person typed as an app: a package or bundle
// id when it looks like one, else a display name.
func appFromText(text string) screen.App {
	text = strings.TrimSpace(text)
	if strings.Contains(text, ".") && !strings.ContainsAny(text, " \t") {
		return screen.App{ID: text}
	}
	return screen.App{Name: text}
}
