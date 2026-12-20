package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/ui"
	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/awake"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/home"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/tailnet"
	"github.com/zero-agentic/automan/internal/telemetry"
	"github.com/zero-agentic/automan/internal/update"
	"github.com/zero-agentic/automan/internal/webconsole"
)

func runDaemon(args []string) error {
	fs := flag.NewFlagSet("automan daemon", flag.ContinueOnError)
	var c gatewayConfig
	c.flags(fs)
	verbose := fs.Bool("v", false, "log debug messages")
	noUpdates := fs.Bool("no-update-check", false, "do not look for new versions of Automan")
	httpAddr := fs.String("http", "", `also serve MCP over Streamable HTTP at this address, such as "`+ui.DefaultRemoteAddr+`"; each request needs the agent token (`+"`automan token`"+`)`)
	console := fs.Bool("console", false, "also serve the web console on this computer, at http://localhost:"+webconsole.Port+", and to your own devices on your tailnet, at https://<this computer's MagicDNS name>:"+webconsole.Port)
	consoleLAN := fs.Bool("console-lan", false, "with --console, also serve it to every device on the local network, without asking who they are")
	if err := fs.Parse(args); err != nil {
		return flagError(err)
	}
	if err := wordsUsageError(fs); err != nil {
		return err
	}
	c.Log = newLogger(os.Stderr, *verbose)
	h, err := resolveHome(c.Fake)
	if err != nil {
		return err
	}
	if err := h.Ensure(); err != nil {
		return err
	}
	c.Home = h
	if oldHomeApplies(c.Fake) {
		leaveOldHome(h, home.FindOld(), c.Log)
	}
	crashes := captureCrashes(h, "daemon", c.Log)
	// Not a plain Stop: a panic runs deferred calls, and a Stop removed the
	// crash file before the runtime wrote the panic to it.
	defer func() { crashes.Exit(recover()) }()
	c.Crashes = crashes

	rg, err := startGateway(c)
	if err != nil {
		return err
	}
	// Once the gateway has closed, as the app's settings say then.
	var restarting bool
	defer func() {
		s := loadSettings(h.Settings(), c.Log)
		stopADBAtQuit(s.StopADBOnQuit, c.Fake, restarting, c.Log)
	}()
	defer rg.Close()
	// Agents' copies of Automan's skill follow this version.
	go refreshSkills(c.Log)
	// The network proxy, recording and its folder, retention, iPhones over
	// Wi-Fi and usage statistics follow the app's settings, when there are
	// any.
	s := loadSettings(h.Settings(), c.Log)
	applyProxy(s, c.Log)
	if err := rg.G.SetRecordingsDir(s.RecordingsDir); err != nil {
		c.Log.Warn("settings: recordings folder", "err", err)
	}
	rg.G.SetRecording(s.Record)
	rg.G.SetSmallerRecordings(s.SmallerRecordings)
	rg.G.SetRetention(s.KeepDays)
	rg.G.SetWiFi(s.IOSWiFi)
	tctx, tstop := context.WithCancel(context.Background())
	defer tstop()
	tel := startTelemetry(tctx, rg, c.Crashes, s, "daemon", c.Fake, c.Log)
	defer tel.Close()
	if !c.Fake {
		// The computer stays awake as for the app (awake.go); fake phones
		// need none of that.
		actx, astop := context.WithCancel(context.Background())
		adone := make(chan struct{})
		go func() {
			defer close(adone)
			keepDaemonAwake(actx, rg.G, s.KeepAwakeAway, awake.Hold, c.Log)
		}()
		defer func() { astop(); <-adone }()
	}
	if *httpAddr != "" {
		if err := rg.Remote.Set(true, *httpAddr); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "MCP over HTTP at %s\n", rg.Remote.URL())
	}
	if *console {
		rg.Console = newWebConsole(rg, webconsole.Options{})
		rg.Console.Set(true, *consoleLAN)
		go printConsole(os.Stderr, rg.Console, *consoleLAN)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rg.srv.Quit = stop
	// The app takes over from a daemon when the person opens it.
	rg.srv.Kind = api.KindDaemon
	upd := newUpdater(h, c.Log)
	if err := startedUpdate(upd, c.Log).Confirm(); err != nil {
		c.Log.Warn("update: confirm", "err", err)
	}
	if !*noUpdates && !c.Fake {
		go daemonUpdates(ctx, upd, c.Log)
	}
	err = rg.Serve(ctx)
	restarting = update.Restarting(h.RestartMarker())
	c.Log.Info("gateway stopping")
	return err
}

// gatewayConfig is what the daemon and the app share.
type gatewayConfig struct {
	// Home is where the gateway keeps everything: ~/.automan, or its fake
	// home with Fake.
	Home            home.Home
	Fake            bool
	ApprovalTimeout time.Duration
	IdleTimeout     time.Duration
	NoScreenshots   bool
	Log             *slog.Logger
	// PIN hands out a phone's saved PIN for unlocking it from the
	// computer (gateway.Options.PIN); nil turns that off, as in the daemon,
	// which has no Settings to turn it on.
	PIN func(ctx context.Context, deviceID string) (string, error)
	// Crashes is the process's crash capture, for usage statistics.
	Crashes *telemetry.Crashes
}

func (c *gatewayConfig) flags(fs *flag.FlagSet) {
	fs.BoolVar(&c.Fake, "fake", false, "use scripted fake phones, in a home of their own")
	fs.DurationVar(&c.ApprovalTimeout, "approval-timeout", 60*time.Second, "how long the person has to answer an approval")
	fs.DurationVar(&c.IdleTimeout, "idle-timeout", 10*time.Minute, "end a lease after this long without calls")
	fs.BoolVar(&c.NoScreenshots, "no-screenshots", false, "do not store before and after screenshots of each step")
}

func newLogger(w *os.File, verbose bool) *slog.Logger {
	level := slog.LevelInfo
	if verbose {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// runningGateway is a gateway with its socket, ready to serve agents and
// clients.
type runningGateway struct {
	Home   home.Home
	Policy *policy.Engine
	G      *gateway.Gateway
	// Remote serves MCP over HTTP while remote agents are on.
	Remote *remoteAgents
	// MCP serves agents, over the socket and HTTP.
	MCP *mcp.Server
	// Console is the web console, once the app or `automan daemon
	// --console` makes it.
	Console *webconsole.Server

	ln  net.Listener
	srv *api.Server
	log *slog.Logger
}

// startGateway takes the per-user socket, loads the rules and starts the
// gateway with real or fake phones.
func startGateway(c gatewayConfig) (*runningGateway, error) {
	log := c.Log
	h := c.Home
	ln, err := api.Listen(h.Socket(), h.Lock())
	if err != nil {
		var running *api.RunningError
		if errors.As(err, &running) {
			return nil, err
		}
		return nil, fmt.Errorf("listen on %s: %w", h.Socket(), err)
	}
	pol, err := policy.Load(h.Rules(), h.Apps())
	if err != nil {
		ln.Close()
		return nil, fmt.Errorf("rules: %w", err)
	}
	var providers []driver.Provider
	if c.Fake {
		providers, _ = demo.World()
		for cat, e := range demo.PolicyApps() {
			pol.AddApps(cat, e)
		}
	} else {
		providers = realProviders(h, log)
		if len(providers) == 0 {
			log.Warn("no device provider could start (adb server, usbmuxd); start an iOS Simulator or Android emulator from the app's Add phone, or use --fake to try Automan with fake phones")
		}
	}

	// Whether new phones wait for the person's Use reaches the providers
	// before the gateway's first discovery (gateway.Options).
	settings := loadSettings(h.Settings(), log)
	g, err := gateway.New(gateway.Options{
		Providers: providers, Policy: pol, Logger: log,
		DataDir: h.History(), RecordingsDir: h.Recordings(), PhoneFilesDir: h.PhoneFiles(), TrafficDir: h.Root(),
		HoldNewPhones:   !settings.AutoAddPhones,
		ApprovalTimeout: c.ApprovalTimeout, IdleTimeout: c.IdleTimeout, NoScreenshots: c.NoScreenshots,
		// Fake phones cannot hurt anything, so agents need no first approval
		// and socket clients may answer approvals (for scripted tests).
		TrustNewAgents: c.Fake,
		PIN:            c.PIN,
		TrafficTailnet: trafficTailnet(c.Fake),
	})
	if err != nil {
		ln.Close()
		return nil, err
	}
	tok, err := api.EnsureToken(h.AgentToken())
	if err != nil {
		g.Close()
		ln.Close()
		return nil, fmt.Errorf("agent token: %w", err)
	}
	m := mcp.New(g, version)
	srv := &api.Server{Gateway: g, MCP: m, Token: tok, Trusted: c.Fake, Version: version, Log: log}
	log.Info("gateway ready", "home", h.Root(), "devices", len(g.Devices()), "fake", c.Fake, "pid", os.Getpid())
	// Automan runs again, however it started (quitmark.go).
	gatewayUp(h, c.Fake, log)
	return &runningGateway{Home: h, Policy: pol, G: g, Remote: newRemoteAgents(m, tok, log), MCP: m,
		ln: ln, srv: srv, log: log}, nil
}

// Serve answers agents and clients on the socket until ctx ends.
func (r *runningGateway) Serve(ctx context.Context) error {
	return r.srv.Serve(ctx, r.ln)
}

// NewToken replaces the agent token, as the person asks in Settings ›
// Agents › Remote agents: the file first, so nothing changes when that
// fails, then what the socket and the HTTP endpoint take. Remote agents'
// sessions end; agents connected over the socket stay, and those that
// connect again read the new token from the file.
func (r *runningGateway) NewToken() (string, error) {
	tok, err := api.NewToken(r.Home.AgentToken())
	if err != nil {
		return "", err
	}
	r.srv.SetToken(tok)
	if r.Remote != nil {
		r.Remote.SetToken(tok)
	}
	r.log.Info("made a new agent token")
	return tok, nil
}

// Close stops the gateway and releases the socket.
func (r *runningGateway) Close() {
	if r.Remote != nil {
		r.Remote.Close()
	}
	if r.Console != nil {
		r.Console.Close()
	}
	r.G.Close()
	r.ln.Close()
}

// trafficTailnet reads Tailscale on this computer, so the traffic proxy
// takes a phone at a Tailscale address only when it is a peer; fake
// phones have none.
func trafficTailnet(fake bool) func(context.Context) (tailnet.Status, error) {
	if fake {
		return nil
	}
	return tailnet.Read
}
