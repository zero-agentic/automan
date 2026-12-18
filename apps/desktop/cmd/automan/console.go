package main

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	opt.Fleet, opt.Log = rg.G, rg.log
	return webconsole.New(opt)
}

// errSchedulesOff answers Run now before the window's scheduler runs.
var errSchedulesOff = errors.New("schedules are not running yet")

// followedMode is the permission mode Automan's own tasks follow: its
// agent's own, else the default of Settings.
func followedMode(g *gateway.Gateway, fallback policy.Mode) policy.Mode {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	agents, _ := g.Agents(ctx)
	for _, ag := range agents {
		if ag.Name == gateway.BuiltinAgent && ag.Mode.Valid() {
			return ag.Mode
		}
	}
	return fallback
}

// printConsole waits a while for the console to answer, and prints where
// it does, or why not.
func printConsole(w io.Writer, c *webconsole.Server) {
	deadline := time.Now().Add(20 * time.Second)
	st := c.State()
	for st.URL == "" && st.Problem == "" && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		st = c.State()
	}
	switch {
	case st.URL != "":
		fmt.Fprintf(w, "Web console at %s\n", st.URL)
	case st.Problem != "":
		fmt.Fprintf(w, "Web console not answering yet (%s) %s\n", st.Problem, st.Detail)
	default:
		fmt.Fprintln(w, "Web console starting")
	}
}
