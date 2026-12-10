package standalone

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/home"
	"github.com/zero-agentic/automan/internal/mcp"
)

// bearer adds a token to every request, as `claude mcp add --header` does.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

func agentClient(t *testing.T, url, token string) *sdk.ClientSession {
	t.Helper()
	tr := &sdk.StreamableClientTransport{Endpoint: url, MaxRetries: -1,
		HTTPClient: &http.Client{Transport: bearer{token, http.DefaultTransport}}}
	cl := sdk.NewClient(&sdk.Implementation{Name: "claude-code", Version: "1.0"}, nil)
	cs, err := cl.Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func agentCall(t *testing.T, cs *sdk.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res.Content[0].(*sdk.TextContent).Text
}

// post sends an initialize with token and returns the status; 0 when
// nothing listens.
func post(t *testing.T, url, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

var approvalRe = regexp.MustCompile(`approval_id[^"]*"([^"]+)"`)

// An agent on the phone, as Claude Code in Termux: off until the person
// turns it on, then the token, the first-connection card on the phone, the
// core's claim while its task runs, and Stop.
func TestAgentsOnThePhone(t *testing.T) {
	data := t.TempDir()
	claims := newFakeClaims()
	h := newHarness(t, func(o *Options) {
		o.Agents, o.AgentsAddr, o.Home, o.Claims = true, "127.0.0.1:0", home.At(data), claims
	})
	<-claims.watching
	c := h.dial(t)

	if st := h.core.State(); st.Agents == nil || st.Agents.On || st.Agents.URL != "" || st.Remote != nil {
		t.Fatalf("off by default: %+v, %+v", st.Agents, st.Remote)
	}
	if r := c.do(map[string]any{"cmd": "agents", "op": "on"}); !r.OK {
		t.Fatalf("on: %+v", r)
	}
	url := h.core.State().Agents.URL
	if !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.HasSuffix(url, mcp.HTTPPath) {
		t.Fatalf("url %q", url)
	}
	r := c.do(map[string]any{"cmd": "agents", "op": "token"})
	token := r.Token
	if !r.OK || len(token) < 20 {
		t.Fatalf("token: %+v", r)
	}
	if runtime.GOOS != "windows" { // Go reports 0666 for any writable file there
		if fi, err := os.Stat(home.At(data).AgentsOnPhone()); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("agents-on-phone.json: %v, %v", fi, err)
		}
	}
	if got := post(t, url, ""); got != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", got)
	}
	if got := post(t, url, "nope"); got != http.StatusUnauthorized {
		t.Fatalf("with another token: %d", got)
	}

	// The first connection names no phone: the phone's state lists it,
	// with the agent's name, and the person allows it there.
	cs := agentClient(t, url, token)
	text := agentCall(t, cs, "phone_connect", map[string]any{"task": "Lunch"})
	m := approvalRe.FindStringSubmatch(text)
	if !strings.HasPrefix(text, "approval_pending") || m == nil {
		t.Fatalf("first connection:\n%s", text)
	}
	var need Need
	for _, n := range h.core.State().Needs {
		if n.ID == m[1] {
			need = n
		}
	}
	if need.ID == "" || !strings.Contains(need.Title, "Claude Code (remote)") || !strings.Contains(need.Detail, "Claude Code (remote)") {
		t.Fatalf("the card for the agent: %+v in %+v", need, h.core.State().Needs)
	}
	if r := c.do(map[string]any{"cmd": "decide", "need": need.ID, "decision": "allow_once"}); !r.OK {
		t.Fatalf("decide: %+v", r)
	}
	text = agentCall(t, cs, "phone_connect", map[string]any{"task": "Lunch", "approval_id": m[1]})
	if !strings.HasPrefix(text, "settled") {
		t.Fatalf("connect once allowed:\n%s", text)
	}
	st := h.core.State()
	if st.Remote == nil || st.Remote.ID == "" || st.Remote.Agent != "Claude Code" || st.Remote.Task != "Lunch" {
		t.Fatalf("remote %+v", st.Remote)
	}

	// The core holds the phone for it, and starts no task of its own.
	eventually(t, "the core claims the phone", func() bool {
		task, held, _, _ := claims.phone()
		return held && task == "Lunch"
	})
	if r := c.do(map[string]any{"cmd": "start", "task": "Set a timer", "key": "sk-test", "base_url": h.url, "model": "fake"}); r.Code != CodeBusy {
		t.Fatalf("start while an agent works: %+v", r)
	}

	// The pill's Stop.
	if r := c.do(map[string]any{"cmd": "stop"}); !r.OK {
		t.Fatalf("stop: %+v", r)
	}
	eventually(t, "the task stops", func() bool { return h.core.State().Remote == nil })
	eventually(t, "the claim is given back", func() bool {
		_, held, _, releases := claims.phone()
		return !held && releases == 1
	})
	if text := agentCall(t, cs, "phone_observe", nil); strings.HasPrefix(text, "settled") {
		t.Fatalf("observe after Stop:\n%s", text)
	}

	// A new token ends the sessions of the old one.
	r = c.do(map[string]any{"cmd": "agents", "op": "new_token"})
	if !r.OK || r.Token == "" || r.Token == token {
		t.Fatalf("new token: %+v", r)
	}
	if _, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "phone_observe"}); err == nil {
		t.Fatal("the old token's session went on")
	}
	if got := post(t, url, token); got != http.StatusUnauthorized {
		t.Fatalf("the old token: %d", got)
	}
	cs = agentClient(t, url, r.Token)
	agentCall(t, cs, "phone_connect", map[string]any{"task": "Lunch"})

	// Off ends them too, and nothing listens.
	if r := c.do(map[string]any{"cmd": "agents", "op": "off"}); !r.OK {
		t.Fatalf("off: %+v", r)
	}
	if st := h.core.State().Agents; st.On || st.URL != "" {
		t.Fatalf("after off: %+v", st)
	}
	if _, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "phone_observe"}); err == nil {
		t.Fatal("a session went on after off")
	}
	if got := post(t, url, r.Token); got != 0 {
		t.Fatalf("after off: status %d", got)
	}
}

// On after a restart, with the same token.
func TestAgentsKept(t *testing.T) {
	data := t.TempDir()
	tune := func(o *Options) { o.Agents, o.AgentsAddr, o.Home = true, "127.0.0.1:0", home.At(data) }
	h := newHarness(t, tune)
	c := h.dial(t)
	c.do(map[string]any{"cmd": "agents", "op": "on"})
	token := c.do(map[string]any{"cmd": "agents", "op": "token"}).Token
	h.core.Close()

	h2 := newHarness(t, tune)
	st := h2.core.State().Agents
	if !st.On || st.URL == "" {
		t.Fatalf("after a restart: %+v", st)
	}
	if got := post(t, st.URL, token); got != http.StatusOK {
		t.Fatalf("the kept token: %d", got)
	}
}

func TestAgentsWhileAComputerHoldsThePhone(t *testing.T) {
	cl := newFakeClaims()
	h := newHarness(t, func(o *Options) { o.Agents, o.AgentsAddr, o.Claims = true, "127.0.0.1:0", cl })
	<-cl.watching
	c := h.dial(t)
	c.do(map[string]any{"cmd": "agents", "op": "on"})
	token := c.do(map[string]any{"cmd": "agents", "op": "token"}).Token
	url := h.core.State().Agents.URL
	cl.computerClaims(&ComputerState{Task: "Lunch", Stoppable: true})
	if got := post(t, url, token); got != http.StatusServiceUnavailable {
		t.Fatalf("while a computer holds the phone: %d", got)
	}
	cl.computerClaims(nil)
	if got := post(t, url, token); got != http.StatusOK {
		t.Fatalf("once it is done: %d", got)
	}
}

// A choice that could not be saved changes nothing.
func TestAgentsNotSaved(t *testing.T) {
	data := t.TempDir()
	if err := os.Mkdir(home.At(data).AgentsOnPhone()+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(o *Options) { o.Agents, o.AgentsAddr, o.Home = true, "127.0.0.1:0", home.At(data) })
	c := h.dial(t)
	if r := c.do(map[string]any{"cmd": "agents", "op": "on"}); r.OK {
		t.Fatal("on without saving")
	}
	if r := c.do(map[string]any{"cmd": "agents", "op": "new_token"}); r.OK {
		t.Fatal("a new token without saving")
	}
	if st := h.core.State().Agents; st.On || st.URL != "" {
		t.Fatalf("after failed saves: %+v", st)
	}
	if tok := c.do(map[string]any{"cmd": "agents", "op": "token"}).Token; tok != "" {
		t.Fatalf("token %q", tok)
	}
}

func TestAgentsLoopbackOnly(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:7465", ":7465", "192.168.1.2:7465", "localhost:7465"} {
		if loopbackAddr(addr) {
			t.Errorf("%s counts as loopback", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:7465", "[::1]:7465", "127.0.0.1:0"} {
		if !loopbackAddr(addr) {
			t.Errorf("%s does not count as loopback", addr)
		}
	}
	if _, err := New(Options{Agents: true, AgentsAddr: "0.0.0.0:7465", Log: quiet}); err == nil {
		t.Fatal("a core listening beyond the phone")
	}
}

// remoteSession connects an agent on the phone for task.
func remoteSession(t *testing.T, h *rig, task string) *gateway.Session {
	t.Helper()
	s := h.core.G.OpenSession(gateway.AgentInfo{Name: "Claude Code" + mcp.RemoteSuffix, Trusted: true})
	t.Cleanup(s.Close)
	if res := s.Connect(context.Background(), gateway.ConnectRequest{Task: task}); res.IsError() {
		t.Fatalf("connect: %+v", res)
	}
	return s
}

// An agent's task stops when the core cannot claim the phone for it.
func TestRemoteClaimRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(f *fakeClaims)
	}{
		{"busy", func(f *fakeClaims) { f.computer = &ComputerState{Task: "Order lunch"} }},
		{"failed", func(f *fakeClaims) { f.fail = errors.New("no claim subscription") }},
	} {
		claims := newFakeClaims()
		h := newHarness(t, func(o *Options) { o.Agents, o.AgentsAddr, o.Claims = true, "127.0.0.1:0", claims })
		<-claims.watching
		claims.mu.Lock()
		c.set(claims)
		claims.mu.Unlock()
		remoteSession(t, h, "Lunch")
		eventually(t, c.name+": the agent's task stops", func() bool { return h.core.State().Remote == nil })
		if _, held, asked, _ := claims.phone(); held || asked == 0 {
			t.Fatalf("%s: held %v, %d claims asked for", c.name, held, asked)
		}
	}
}

// The end of the core's own task leaves an agent's claim alone, and the
// core's next task keeps the claim when it starts before the core heard
// that the agent's task ended.
func TestRemoteClaimHandover(t *testing.T) {
	claims := newFakeClaims()
	h := newHarness(t, func(o *Options) { o.Agents, o.AgentsAddr, o.Claims = true, "127.0.0.1:0", claims })
	<-claims.watching
	s := remoteSession(t, h, "Lunch")
	eventually(t, "the core claims the phone for the agent", func() bool {
		task, held, _, _ := claims.phone()
		return held && task == "Lunch"
	})
	h.core.mu.Lock()
	run := h.core.run
	h.core.mu.Unlock()
	h.core.ended(run)
	if _, held, _, releases := claims.phone(); !held || releases != 0 {
		t.Fatalf("after the core's own task ended: held %v, %d releases", held, releases)
	}
	s.Close()
	eventually(t, "the claim is given back", func() bool {
		_, held, _, releases := claims.phone()
		return !held && releases == 1
	})

	h.core.startMu.Lock()
	h.core.remote = "t_ended"
	h.core.startMu.Unlock()
	waiting := make(chan struct{}, 1)
	h.waitingTask(waiting)
	if r := h.dial(t).do(map[string]any{"cmd": "start", "task": "Look around", "key": "sk-test", "base_url": h.url, "model": "fake"}); !r.OK {
		t.Fatalf("start: %+v", r)
	}
	<-waiting
	h.core.claimRemote()
	if task, held, _, releases := claims.phone(); !held || task != "Look around" || releases != 1 {
		t.Fatalf("the core's task: %q, held %v, %d releases", task, held, releases)
	}
}
