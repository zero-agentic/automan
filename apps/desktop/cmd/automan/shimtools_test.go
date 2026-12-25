package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/home"
	"github.com/zero-agentic/automan/internal/update"
)

// fakeToolsGateway is a gateway on the socket that speaks just enough MCP:
// its version and tools, and tool calls answered with their arguments.
type fakeToolsGateway struct {
	ln    *api.Listener
	conns chan net.Conn
}

func startFakeToolsGateway(t *testing.T, d home.Home, version string, connectProps ...string) *fakeToolsGateway {
	t.Helper()
	ln, err := api.Listen(d.Socket(), d.Lock())
	if err != nil {
		t.Fatal(err)
	}
	props := map[string]any{}
	for _, p := range connectProps {
		props[p] = map[string]any{"type": "string"}
	}
	tools, _ := json.Marshal(map[string]any{"tools": []any{
		map[string]any{"name": "phone_connect", "inputSchema": map[string]any{"type": "object", "properties": props}},
		map[string]any{"name": "phone_observe", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
	}})
	g := &fakeToolsGateway{ln: ln, conns: make(chan net.Conn, 4)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			g.conns <- c
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				if _, err := br.ReadBytes('\n'); err != nil {
					return
				}
				io.WriteString(c, `{"ok":true}`+"\n")
				for {
					line, err := br.ReadBytes('\n')
					if err != nil {
						return
					}
					var req struct {
						ID     json.RawMessage `json:"id"`
						Method string          `json:"method"`
						Params json.RawMessage `json:"params"`
					}
					json.Unmarshal(line, &req)
					if len(req.ID) == 0 {
						continue
					}
					var result []byte
					switch req.Method {
					case "initialize":
						result, _ = json.Marshal(map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{"listChanged": true}},
							"serverInfo": map[string]any{"name": "automan", "version": version}})
					case "tools/list":
						result = tools
					case "tools/call":
						result, _ = json.Marshal(map[string]any{"content": []any{map[string]any{"type": "text", "text": "args " + string(req.Params)}}})
					default:
						result = []byte(`{}`)
					}
					c.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":` + string(result) + "}\n"))
				}
			}()
		}
	}()
	return g
}

// stop ends the gateway and its connections.
func (g *fakeToolsGateway) stop() {
	g.ln.Close()
	for {
		select {
		case c := <-g.conns:
			c.Close()
		default:
			return
		}
	}
}

// shimPipes is a shim in a data folder of its own, what it reads from its
// agent, and the agent's transport to it.
func shimPipes(t *testing.T) (home.Home, *shimSession, io.Reader, *sdk.IOTransport) {
	t.Helper()
	base := "/tmp" // Unix socket paths must stay short
	if runtime.GOOS == "windows" {
		base = ""
	}
	dir, err := os.MkdirTemp(base, "automan-shim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	d := home.At(dir)
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := newShimSession(d, "tok", outW)
	s.poll = 20 * time.Millisecond
	return d, s, inR, &sdk.IOTransport{Reader: outR, Writer: inW}
}

// runShim connects the shim to the gateway and runs it until the test ends.
func runShim(t *testing.T, s *shimSession, agentIn io.Reader) {
	t.Helper()
	conn, err := api.Dial(s.home.Socket())
	if err != nil {
		t.Fatal(err)
	}
	br, err := greetMCP(conn, "tok")
	if err != nil {
		t.Fatal(err)
	}
	go s.run(conn, br, agentIn)
	t.Cleanup(func() { agentIn.(io.Closer).Close() })
}

func markRestart(d home.Home) {
	(&update.Updater{RestartMarker: d.RestartMarker()}).MarkRestart()
}

// TestShimToolsAfterAnUpdate: when the shim reconnects to a newer Automan
// whose tools differ, it tells the agent to list them again, and until the
// agent does, the results of calls of a changed tool say the definitions
// are out of date.
func TestShimToolsAfterAnUpdate(t *testing.T) {
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = ""
	}
	dir, err := os.MkdirTemp(base, "automan-shim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	d := home.At(dir)
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	old := startFakeToolsGateway(t, d, "2026.1110.20", "task")
	conn, err := api.Dial(d.Socket())
	if err != nil {
		t.Fatal(err)
	}
	br, err := greetMCP(conn, "tok")
	if err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := newShimSession(d, "tok", outW)
	done := make(chan error, 1)
	go func() { done <- s.run(conn, br, inR) }()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})

	lines := make(chan string, 16)
	go func() {
		r := bufio.NewReader(outR)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				close(lines)
				return
			}
			lines <- line
		}
	}()
	next := func() string {
		t.Helper()
		select {
		case l := <-lines:
			return l
		case <-time.After(10 * time.Second):
			t.Fatal("no message from the shim")
			return ""
		}
	}
	send := func(msg string) { io.WriteString(inW, msg+"\n") }
	call := func(id string, args string) string {
		t.Helper()
		send(`{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"phone_connect","arguments":` + args + `}}`)
		return next()
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	next()
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	next()
	if r := call("3", `{"task":"a"}`); strings.Contains(r, "Note from Automan") {
		t.Fatalf("a note before any update: %s", r)
	}

	// Automan restarts for an update; the new version's phone_connect takes
	// a connection.
	(&update.Updater{RestartMarker: d.RestartMarker()}).MarkRestart()
	old.stop()
	cur := startFakeToolsGateway(t, d, "2026.1110.27", "task", "connection")
	t.Cleanup(cur.stop)
	if l := next(); !strings.Contains(l, "notifications/tools/list_changed") {
		t.Fatalf("want list_changed, got %s", l)
	}

	// A client that ignores it, and drops the connection it does not know.
	r := call("4", `{"task":"b"}`)
	for _, want := range []string{"Note from Automan", "2026.1110.27", "Automan 2026.1110.20", "`connection`", "Restart Automan's MCP server"} {
		if !strings.Contains(r, want) {
			t.Fatalf("note lacks %q: %s", want, r)
		}
	}
	var res struct {
		ID     int `json:"id"`
		Result struct {
			Content []struct{ Type, Text string } `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(r), &res); err != nil || res.ID != 4 || len(res.Result.Content) != 2 || !strings.HasPrefix(res.Result.Content[0].Text, "args") {
		t.Fatalf("result: %v %s", err, r)
	}
	// Once per tool, but always when a call passes what its definitions lack.
	if r := call("5", `{"task":"c"}`); strings.Contains(r, "Note from Automan") {
		t.Fatalf("the note again: %s", r)
	}
	if r := call("6", `{"task":"c","connection":"helper"}`); !strings.Contains(r, "Automan received") {
		t.Fatalf("no note on an argument the definitions lack: %s", r)
	}

	// The agent lists the tools again: no more notes.
	send(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`)
	if l := next(); !strings.Contains(l, "connection") {
		t.Fatalf("tools: %s", l)
	}
	if r := call("8", `{"task":"d","connection":"helper"}`); strings.Contains(r, "Note from Automan") {
		t.Fatalf("a note after listing again: %s", r)
	}
}

// startSDKGateway is a gateway on the socket with the MCP server of the SDK,
// as Automan's: it speaks every protocol version the SDK does.
func startSDKGateway(t *testing.T, d home.Home, version string, connectProps ...string) (stop func()) {
	t.Helper()
	ln, err := api.Listen(d.Socket(), d.Lock())
	if err != nil {
		t.Fatal(err)
	}
	props := map[string]any{}
	for _, p := range connectProps {
		props[p] = map[string]any{"type": "string"}
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: "automan", Version: version}, nil)
	srv.AddTool(&sdk.Tool{Name: "phone_connect", InputSchema: map[string]any{"type": "object", "properties": props}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "connected"}}}, nil
		})
	g := &fakeToolsGateway{ln: ln, conns: make(chan net.Conn, 4)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			g.conns <- c
			br := bufio.NewReader(c)
			if _, err := br.ReadBytes('\n'); err != nil {
				continue
			}
			io.WriteString(c, `{"ok":true}`+"\n")
			srv.Connect(context.Background(), &sdk.IOTransport{Reader: io.NopCloser(br), Writer: c}, nil)
		}
	}()
	return g.stop
}

// An agent on the protocol without initialize (2026-07-28), as Claude Code
// 2.1.358 speaks it, hears of changed tools as well: after an update, and after
// the person quit Automan and opened a newer one.
func TestShimToolsWithoutInitialize(t *testing.T) {
	for _, update := range []bool{true, false} {
		name := "quit"
		if update {
			name = "update"
		}
		t.Run(name, func(t *testing.T) {
			d, s, agentIn, agentOut := shimPipes(t)
			stop := startSDKGateway(t, d, "2026.1110.20", "task")
			runShim(t, s, agentIn)

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			changed := make(chan struct{}, 4)
			cl := sdk.NewClient(&sdk.Implementation{Name: "t", Version: "1"}, &sdk.ClientOptions{
				ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) { changed <- struct{}{} }})
			cs, err := cl.Connect(ctx, agentOut, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			if v := cs.InitializeResult().ProtocolVersion; v < "2026-07-28" {
				t.Fatalf("the agent speaks %s, with an initialize", v)
			}
			call := func() string {
				t.Helper()
				res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "phone_connect", Arguments: map[string]any{"task": "a"}})
				if err != nil {
					t.Fatal(err)
				}
				var b strings.Builder
				for _, c := range res.Content {
					b.WriteString(c.(*sdk.TextContent).Text + "\n")
				}
				return b.String()
			}
			if _, err := cs.ListTools(ctx, nil); err != nil {
				t.Fatal(err)
			}

			if update {
				markRestart(d)
			}
			stop()
			if !update {
				for !strings.Contains(call(), "Automan is not running") {
					time.Sleep(10 * time.Millisecond)
				}
			}
			t.Cleanup(startSDKGateway(t, d, "2026.1110.27", "task", "connection"))
			select {
			case <-changed:
			case <-time.After(5 * time.Second):
				t.Error("the agent did not hear that the tools changed")
			}
			r := call()
			for _, want := range []string{"Note from Automan", "2026.1110.27", "Automan 2026.1110.20", "`connection`"} {
				if !strings.Contains(r, want) {
					t.Fatalf("note lacks %q: %s", want, r)
				}
			}
			if _, err := cs.ListTools(ctx, nil); err != nil {
				t.Fatal(err)
			}
			if r := call(); strings.Contains(r, "Note from Automan") {
				t.Fatalf("a note after listing again: %s", r)
			}
		})
	}
}

// A subscription the agent opens while Automan is closed is taken, not
// refused, and hears of the tools of the Automan opened later; one it
// cancelled meanwhile does not.
func TestShimSubscribeWhileAutomanIsClosed(t *testing.T) {
	d, s, agentIn, agentOut := shimPipes(t)
	stop := startSDKGateway(t, d, "2026.1110.20", "task")
	runShim(t, s, agentIn)
	lines := make(chan string, 16)
	go func() {
		r := bufio.NewReader(agentOut.Reader)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			lines <- line
		}
	}()
	next := func() string {
		t.Helper()
		select {
		case l := <-lines:
			return l
		case <-time.After(5 * time.Second):
			t.Fatal("no message from the shim")
			return ""
		}
	}
	const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}`
	send := func(id, method, params string) {
		io.WriteString(agentOut.Writer, `{"jsonrpc":"2.0","id":`+id+`,"method":"`+method+`","params":{`+params+meta+"}}\n")
	}
	// The agent first tries a protocol newer than Automan's, and is refused.
	io.WriteString(agentOut.Writer, `{"jsonrpc":"2.0","id":0,"method":"tools/list","params":{`+
		strings.Replace(meta, "2026-07-28", "2099-01-01", 1)+"}}\n")
	if l := next(); !strings.Contains(l, `"error"`) {
		t.Fatalf("a protocol Automan does not speak: %s", l)
	}
	send("1", "tools/list", "")
	next()
	stop()
	for id := 2; ; id++ {
		send(strconv.Itoa(id), "tools/call", `"name":"phone_connect","arguments":{},`)
		if strings.Contains(next(), "Automan is not running") {
			break
		}
	}
	for _, id := range []string{`"gone"`, `"kept"`} {
		send(id, "subscriptions/listen", `"notifications":{"toolsListChanged":true},`)
		if l := next(); !strings.Contains(l, "notifications/subscriptions/acknowledged") || !strings.Contains(l, id) {
			t.Fatalf("subscribing while Automan is closed: %s", l)
		}
	}
	io.WriteString(agentOut.Writer, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"gone"}}`+"\n")
	send("99", "tools/call", `"name":"phone_connect","arguments":{},`)
	next()

	t.Cleanup(startSDKGateway(t, d, "2026.1110.27", "task", "connection"))
	changed := func(id string) {
		t.Helper()
		for {
			l := next()
			if strings.Contains(l, `"gone"`) {
				t.Fatalf("a message for a cancelled subscription: %s", l)
			}
			if strings.Contains(l, "notifications/tools/list_changed") {
				if !strings.Contains(l, `"io.modelcontextprotocol/subscriptionId":"`+id+`"`) {
					t.Fatalf("list_changed without the subscription's id: %s", l)
				}
				return
			}
		}
	}
	changed("kept")
	// A subscription that arrives after the change hears of it too.
	send(`"late"`, "subscriptions/listen", `"notifications":{"toolsListChanged":true},`)
	changed("late")
	// Not one of an agent that listed the new tools.
	send("100", "tools/list", "")
	next()
	send(`"current"`, "subscriptions/listen", `"notifications":{"toolsListChanged":true},`)
	if l := next(); !strings.Contains(l, "notifications/subscriptions/acknowledged") {
		t.Fatalf("subscribing with the current tools: %s", l)
	}
	send("101", "tools/list", "")
	if l := next(); !strings.Contains(l, `"id":101`) {
		t.Fatalf("a message on a subscription with the current tools: %s", l)
	}
}

// A reconnect to a gateway with the same tools says nothing.
func TestStaleNoteSameTools(t *testing.T) {
	tools, _ := parseTools(json.RawMessage(`{"tools":[{"name":"phone_connect","inputSchema":{"properties":{"task":{}}}}]}`))
	s := &shimSession{tools: shimTools{seen: tools, now: tools, version: "2"}}
	if n := s.staleNoteLocked("phone_connect", []string{"task", "connection"}); n != "" {
		t.Fatalf("note: %s", n)
	}
}
