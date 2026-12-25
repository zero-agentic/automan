package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/webconsole"
)

// newWebConsole returns the web console of the gateway's phones, with
// what opt adds of the runner and Settings (none for `automan daemon`);
// off until Settings › Phones › Web console or `automan daemon --console`
// turns it on.
func newWebConsole(rg *runningGateway, opt webconsole.Options) *webconsole.Server {
	opt.Fleet, opt.Log, opt.Dir = rg.G, rg.log, rg.Home.WebConsole()
	return webconsole.New(opt)
}

// errSchedulesOff answers Run now before the window's scheduler runs.
var errSchedulesOff = errors.New("schedules are not running yet")

// errSettingsOff answers a change of Ask Automan's settings before the
// window runs.
var errSettingsOff = errors.New("Automan's window is not running yet")

// followedMode is the permission mode Automan's own tasks follow: its
// agent's own, else the default of Settings; agent says it is the
// agent's.
func followedMode(g *gateway.Gateway, fallback policy.Mode) (m policy.Mode, agent bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	agents, _ := g.Agents(ctx)
	for _, ag := range agents {
		if ag.Name == gateway.BuiltinAgent && ag.Mode.Valid() {
			return ag.Mode, true
		}
	}
	return fallback, false
}

// printConsole waits a while for the console to answer, and prints where
// it does, or why not, on each network: the tailnet until its
// certificate comes.
func printConsole(w io.Writer, c *webconsole.Server, lan bool) {
	settled := func(r webconsole.Reach) bool {
		return len(r.URLs) > 0 || r.Problem != "" && r.Problem != webconsole.CertPending
	}
	deadline := time.Now().Add(3 * time.Minute)
	st := c.State()
	for !(settled(st.Local) && settled(st.Tailnet) && (!lan || settled(st.LAN))) && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		st = c.State()
	}
	line := func(where string, r webconsole.Reach) {
		switch {
		case len(r.URLs) > 0:
			fmt.Fprintf(w, "Web console %s at %s\n", where, strings.Join(r.URLs, ", "))
		case r.Problem != "":
			fmt.Fprintf(w, "Web console %s not answering (%s) %s\n", where, r.Problem, r.Detail)
		default:
			fmt.Fprintf(w, "Web console %s starting\n", where)
		}
	}
	line("on this computer", st.Local)
	line("on your tailnet", st.Tailnet)
	if lan {
		line("on the local network", st.LAN)
	}
}
