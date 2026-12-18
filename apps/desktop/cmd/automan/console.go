package main

import (
	"fmt"
	"io"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/webconsole"
)

// newWebConsole returns the web console of the gateway's phones and, with
// jobs, of the runner's tasks; off until Settings › Phones › Web console
// or `automan daemon --console` turns it on.
func newWebConsole(rg *runningGateway, jobs webconsole.Jobs) *webconsole.Server {
	return webconsole.New(webconsole.Options{
		Fleet:   rg.G,
		Jobs:    jobs,
		Log:     rg.log,
		Strings: locales.Console,
	})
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
