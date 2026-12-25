// These tests stop daemons with SIGTERM, which Windows lacks.

//go:build !windows

package main

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/update"
)

// startFakeDaemon runs `automan daemon --fake` until stopped or the test
// ends.
func startFakeDaemon(t *testing.T, bin, home string) (stop func()) {
	t.Helper()
	cmd := exec.Command(bin, "daemon", "--fake", "--no-update-check")
	cmd.Env = env(home)
	var logs bytes.Buffer
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
			<-exited
		}
		if t.Failed() {
			t.Logf("daemon log:\n%s", logs.String())
		}
	}
	t.Cleanup(stop)
	waitSocket(t, dirsFor(t, home).Fake())
	return stop
}

// TestShimReconnectsAfterAnUpdate: when the gateway goes away because Automan
// restarts for an update, `automan mcp` waits for the new one and the agent's
// session goes on.
func TestShimReconnectsAfterAnUpdate(t *testing.T) {
	bin := buildAutoman(t)
	home := automanHome(t)
	d := dirsFor(t, home).Fake()
	stop := startFakeDaemon(t, bin, home)

	agent := startMCP(t, bin, home, "claude-code", "--fake")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := agent.cs.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	text, isErr := agent.call(t, "phone_connect", map[string]any{"device": "Pixel 9 (fake)", "task": "Before the update"})
	if isErr {
		t.Fatalf("connect: %s", text)
	}
	// A batch whose first step is done when Automan restarts.
	type answer struct {
		res *sdk.CallToolResult
		err error
	}
	waiting := make(chan answer, 1)
	go func() {
		res, err := agent.cs.CallTool(ctx, &sdk.CallToolParams{Name: "phone_batch", Arguments: map[string]any{"steps": []any{
			map[string]any{"tool": "launch", "app": "Settings"},
			map[string]any{"tool": "wait_for", "text": "Never shown", "timeout_ms": 30000},
		}}})
		waiting <- answer{res, err}
	}()
	time.Sleep(2 * time.Second)

	// The app marks its restart before it quits for an update.
	(&update.Updater{RestartMarker: d.RestartMarker()}).MarkRestart()
	stop()
	restarted := make(chan func())
	go func() {
		time.Sleep(2 * time.Second) // the new version takes a moment
		restarted <- startFakeDaemon(t, bin, home)
	}()
	tools, err := agent.cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("the session did not survive the restart: %v", err)
	}
	if len(tools.Tools) == 0 {
		t.Fatal("no tools after the restart")
	}
	stop2 := <-restarted
	// The agent must not hear to call it again: that would repeat the step.
	select {
	case a := <-waiting:
		if a.err != nil {
			t.Fatalf("a batch cut off by the restart: %v", a.err)
		}
		if tc, ok := a.res.Content[0].(*sdk.TextContent); !a.res.IsError || !ok || tc.Text != restartDuring {
			t.Fatalf("a batch cut off by the restart: %v %+v", a.res.IsError, a.res.Content[0])
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a batch cut off by the restart got no answer")
	}
	text, isErr = agent.call(t, "phone_connect", map[string]any{"device": "Pixel 9 (fake)", "task": "After the update"})
	if isErr || !strings.Contains(text, "Pixel 9 (fake)") {
		t.Fatalf("connect after the restart: %s", text)
	}
	if update.Restarting(d.RestartMarker()) {
		t.Error("the new gateway left the restart marker")
	}
	stop2()
}

// TestShimWaitsForAutomanToOpenAgain: when the person quits Automan, `automan
// mcp` keeps the agent's session, answers its calls at once that Automan is
// not running, and picks Automan up again once it is opened (field test
// #20). It does not start Automan itself.
func TestShimWaitsForAutomanToOpenAgain(t *testing.T) {
	bin := buildAutoman(t)
	home := automanHome(t)
	d := dirsFor(t, home).Fake()
	stop := startFakeDaemon(t, bin, home)

	agent := startMCP(t, bin, home, "claude-code", "--fake")
	text, isErr := agent.call(t, "phone_connect", map[string]any{"device": "Pixel 9 (fake)", "task": "Before quitting"})
	if isErr {
		t.Fatalf("connect: %s", text)
	}
	// A call waiting when Automan quits gets an answer, and the session
	// stays.
	waiting := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, err := agent.cs.CallTool(ctx, &sdk.CallToolParams{Name: "phone_wait_for",
			Arguments: map[string]any{"text": "Never shown", "timeout_ms": 30000}})
		waiting <- err
	}()
	time.Sleep(500 * time.Millisecond)
	stop()
	select {
	case err := <-waiting:
		if err != nil {
			t.Fatalf("a call that waited when Automan quit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a call that waited when Automan quit got no answer")
	}

	start := time.Now()
	text, isErr = agent.call(t, "phone_observe", map[string]any{})
	if !isErr || !strings.Contains(text, "Automan is not running") || time.Since(start) > 5*time.Second {
		t.Fatalf("a call while Automan is closed (%v): %v %s", time.Since(start), isErr, text)
	}
	if c, err := api.Dial(d.Socket()); err == nil {
		c.Close()
		t.Fatal("the shim started Automan again")
	}

	// The person opens Automan: the session goes on.
	startFakeDaemon(t, bin, home)
	deadline := time.Now().Add(20 * time.Second)
	for {
		text, isErr = agent.call(t, "phone_connect", map[string]any{"device": "Pixel 9 (fake)", "task": "After opening Automan again"})
		if !isErr {
			break
		}
		if !strings.Contains(text, "Automan is not running") || time.Now().After(deadline) {
			t.Fatalf("connect after opening Automan again: %s", text)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.Contains(text, "Pixel 9 (fake)") {
		t.Fatalf("connect after opening Automan again: %s", text)
	}
	if tools, err := agent.cs.ListTools(context.Background(), nil); err != nil || len(tools.Tools) == 0 {
		t.Fatalf("tools after opening Automan again: %v", err)
	}
}

// TestNothingStartsAutomanAfterAQuit: once the person quit Automan (here with
// `automan quit`), a new `automan task` and a new `automan mcp` do not start it
// (issue #142). The shim starts the agent's session anyway, answers its
// calls that Automan is not running, and picks Automan up once it is opened.
func TestNothingStartsAutomanAfterAQuit(t *testing.T) {
	bin := buildAutoman(t)
	home := automanHome(t)
	// The fake daemon stands in for Automan: the plain commands run in its
	// home, which a fake home keeps no quit marker in otherwise.
	d := dirsFor(t, home).Fake()
	startFakeDaemon(t, bin, home)
	plain := d.Root()

	quit := exec.Command(bin, "quit")
	quit.Env = env(plain)
	if out, err := quit.CombinedOutput(); err != nil {
		t.Fatalf("automan quit: %v\n%s", err, out)
	}
	if !quitByPerson(d) {
		t.Fatal("automan quit left no marker")
	}
	notRunningNow := func(when string) {
		t.Helper()
		if c, err := api.Dial(d.Socket()); err == nil {
			c.Close()
			t.Fatalf("%s: Automan was started again", when)
		}
	}

	task := exec.Command(bin, "task", "list")
	task.Env = env(plain)
	out, err := task.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != exitTaskError || !strings.Contains(string(out), "the person quit it") {
		t.Fatalf("automan task after the quit: %v\n%s", err, out)
	}
	notRunningNow("automan task")

	agent := startMCP(t, bin, plain, "claude-code")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tools, err := agent.cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) == 0 {
		t.Fatalf("tools after the quit: %v", err)
	}
	text, isErr := agent.call(t, "phone_connect", map[string]any{"device": "Pixel 9 (fake)", "task": "After the quit"})
	if !isErr || !strings.Contains(text, "Automan is not running") {
		t.Fatalf("a call after the quit: %v %s", isErr, text)
	}
	time.Sleep(1500 * time.Millisecond) // the shim looks for Automan meanwhile
	notRunningNow("automan mcp")

	// The person opens Automan: the session goes on with it.
	startFakeDaemon(t, bin, home)
	deadline := time.Now().Add(20 * time.Second)
	for {
		text, isErr = agent.call(t, "phone_connect", map[string]any{"device": "Pixel 9 (fake)", "task": "After opening Automan"})
		if !isErr {
			break
		}
		if !strings.Contains(text, "Automan is not running") || time.Now().After(deadline) {
			t.Fatalf("connect after opening Automan: %s", text)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.Contains(text, "Pixel 9 (fake)") {
		t.Fatalf("connect after opening Automan: %s", text)
	}
}
