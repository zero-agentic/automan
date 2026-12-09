package standalone

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
)

// Agents on this phone (docs/notes/standalone-phone.md, "Agents on this
// phone"): while the person has them on, the core serves its MCP tools over
// Streamable HTTP on the phone's loopback address, for an agent that runs
// on the phone itself, such as Claude Code in Termux. Off by default. The
// endpoint is desktop Automan's (mcp.HTTP): the token as a bearer token,
// each agent's first connection on the person's card, and the gateway's
// rules, approvals and Stop.
//
//	{"cmd":"agents","op":"on"|"off"}  → {"ok":true}
//	{"cmd":"agents","op":"token"}     → {"ok":true,"token":"..."}
//	{"cmd":"agents","op":"new_token"} → {"ok":true,"token":"..."}  sessions with the old one end
//
// State.Agents says whether it is on and where it listens, State.Remote
// which agent's task runs. The core claims the phone while that task runs,
// as for its own.

// DefaultAgentsAddr is where agents on the phone connect.
const DefaultAgentsAddr = "127.0.0.1:7465"

// AgentsState is the endpoint for agents on the phone.
type AgentsState struct {
	On    bool   `json:"on"`
	URL   string `json:"url,omitempty"`   // while it serves
	Error string `json:"error,omitempty"` // why it does not, while on
}

// RemoteState is the running task of an agent other than Automan's own.
type RemoteState struct {
	ID    string `json:"id"`
	Agent string `json:"agent"` // "Claude Code"
	Task  string `json:"task"`
	State string `json:"state"`
}

// ErrNoAgents is an agents command to a core without them.
var ErrNoAgents = errors.New("standalone: agents on this phone are not available here")

// agentsConfig is agents.json (0600).
type agentsConfig struct {
	On    bool   `json:"on"`
	Token string `json:"token"`
}

// localAgents serves MCP over HTTP to agents on the phone.
type localAgents struct {
	c    *Core
	path string // agents.json; "" keeps the setting in memory
	addr string

	mu  sync.Mutex
	cfg agentsConfig
	ln  net.Listener
	srv *http.Server
	h   *mcp.HTTP
	err string
}

func newLocalAgents(c *Core, dataDir, addr string) (*localAgents, error) {
	if addr == "" {
		addr = DefaultAgentsAddr
	}
	if !loopbackAddr(addr) {
		return nil, fmt.Errorf("standalone: agents listen on the phone's loopback address only, not %s", addr)
	}
	a := &localAgents{c: c, addr: addr}
	if dataDir != "" {
		a.path = filepath.Join(dataDir, "agents.json")
		b, err := os.ReadFile(a.path)
		switch {
		case err == nil:
			if err := json.Unmarshal(b, &a.cfg); err != nil {
				// Off rather than no core at all.
				c.log.Error("standalone: agents.json", "err", err)
				a.cfg = agentsConfig{}
			}
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	if a.cfg.On {
		a.mu.Lock()
		a.startLocked()
		a.mu.Unlock()
	}
	return a, nil
}

// loopbackAddr reports whether addr is host:port on a loopback address.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

func (a *localAgents) state() AgentsState {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := AgentsState{On: a.cfg.On, Error: a.err}
	if a.ln != nil {
		st.URL = "http://" + a.ln.Addr().String() + mcp.HTTPPath
	}
	return st
}

// set turns the endpoint on or off and keeps the choice. On again while it
// could not listen tries again.
func (a *localAgents) set(on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on == a.cfg.On && (!on || a.srv != nil) {
		return nil
	}
	cfg := a.cfg
	cfg.On = on
	if on && cfg.Token == "" {
		cfg.Token = rand.Text()
	}
	if err := a.save(cfg); err != nil {
		return err
	}
	a.cfg = cfg
	a.stopLocked()
	if on {
		a.startLocked()
	}
	return nil
}

func (a *localAgents) token() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Token
}

// newToken replaces the token: the sessions that used the old one end,
// with their tasks and approvals.
func (a *localAgents) newToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.cfg
	cfg.Token = rand.Text()
	if err := a.save(cfg); err != nil {
		return "", err
	}
	a.cfg = cfg
	if a.h != nil {
		a.h.SetToken(a.cfg.Token)
	}
	return a.cfg.Token, nil
}

// save writes cfg to agents.json.
func (a *localAgents) save(cfg agentsConfig) error {
	if a.path == "" {
		return nil
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	tmp := a.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.path)
}

// startLocked listens; a failure, such as the port taken, shows in the
// state.
func (a *localAgents) startLocked() {
	a.err = ""
	ln, err := net.Listen("tcp", a.addr)
	if err != nil {
		a.err = err.Error()
		a.c.log.Warn("standalone: agents on this phone", "addr", a.addr, "err", err)
		return
	}
	h := a.c.MCP.HTTP(a.cfg.Token)
	srv := &http.Server{Handler: a.handler(h), ReadHeaderTimeout: 10 * time.Second}
	a.ln, a.srv, a.h = ln, srv, h
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.c.log.Warn("standalone: agents on this phone stopped", "err", err)
		}
	}()
	a.c.log.Info("standalone: agents on this phone on", "url", "http://"+ln.Addr().String()+mcp.HTTPPath)
}

// stopLocked ends every session, with its lease and approvals, then stops
// listening.
func (a *localAgents) stopLocked() {
	a.err = ""
	if a.srv == nil {
		return
	}
	a.h.CloseSessions()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	a.srv.Shutdown(ctx)
	a.ln, a.srv, a.h = nil, nil, nil
	a.c.log.Info("standalone: agents on this phone off")
}

func (a *localAgents) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
}

// handler refuses agents while Automan on a computer holds the phone.
func (a *localAgents) handler(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cl := a.c.opt.Claims; cl != nil {
			if _, _, held := cl.Computer(); held {
				http.Error(w, "Automan on a computer is using this phone; try again once it is done.", http.StatusServiceUnavailable)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// agents answers the agents command.
func (c *Core) agents(r request) reply {
	a := c.local
	if a == nil {
		return reply{Error: ErrNoAgents.Error()}
	}
	switch r.Op {
	case "on", "off":
		if err := a.set(r.Op == "on"); err != nil {
			return reply{Error: err.Error()}
		}
		c.changed()
		return reply{OK: true}
	case "token":
		return reply{OK: true, Token: a.token()}
	case "new_token":
		tok, err := a.newToken()
		if err != nil {
			return reply{Error: err.Error()}
		}
		c.changed()
		return reply{OK: true, Token: tok}
	}
	return reply{Error: fmt.Sprintf("unknown agents op %q", r.Op)}
}

// remoteTask is the running task of an agent other than Automan's own on
// the phone, if any.
func remoteTask(tasks []gateway.TaskView, device string) *RemoteState {
	for _, t := range tasks {
		if t.DeviceID != device || !t.Ended.IsZero() || t.Agent == gateway.BuiltinAgent {
			continue
		}
		return &RemoteState{ID: t.ID, Agent: strings.TrimSuffix(t.Agent, mcp.RemoteSuffix), Task: t.Title, State: string(t.State)}
	}
	return nil
}

// remoteRuns reports whether an agent on the phone runs a task on device.
func (c *Core) remoteRuns(device string) bool {
	return c.local != nil && remoteTask(c.G.Tasks(), device) != nil
}

// followRemote claims the phone while an agent on it runs a task, and gives
// it back once the task ended, as for the core's own task. A computer that
// holds the phone stops the task.
func (c *Core) followRemote(wake <-chan struct{}) {
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-wake:
		}
		c.claimRemote()
	}
}

func (c *Core) claimRemote() {
	c.startMu.Lock()
	defer c.startMu.Unlock()
	d, ok := c.device()
	var r *RemoteState
	if ok {
		r = remoteTask(c.G.Tasks(), d.Info.ID)
	}
	switch {
	case r == nil && c.remote != "":
		c.remote = ""
		ctx, cancel := context.WithTimeout(context.Background(), claimWait)
		defer cancel()
		c.opt.Claims.Release(ctx)
	case r != nil && r.ID != c.remote:
		ctx, cancel := context.WithTimeout(c.ctx, claimWait)
		busy, err := c.opt.Claims.Claim(ctx, r.Task)
		cancel()
		if err != nil || busy {
			c.log.Warn("standalone: an agent's task could not claim the phone; stopping it", "busy", busy, "err", err)
			_ = c.G.Stop(d.Info.ID)
			return
		}
		c.remote = r.ID
	}
}
