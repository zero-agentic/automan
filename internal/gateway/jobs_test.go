package gateway

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/internal/screen"
)

// fakeJobs is the job runner the gateway asks about one job.
type fakeJobs struct {
	mu   sync.Mutex
	job  string
	asks func(job, device string, ask Ask) bool
	seen []Ask // what Covers was asked
	// allows answers Allowed; allowedAsked is what it was asked.
	allows       func(row int, ask Ask) bool
	allowedAsked []Ask
}

func newFakeJobs() *fakeJobs { return &fakeJobs{job: "j1"} }

func (f *fakeJobs) Covers(job, device string, ask Ask) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, ask)
	return job == f.job && f.asks != nil && f.asks(job, device, ask)
}

func (f *fakeJobs) Allowed(job string, row int, device string, ask Ask) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowedAsked = append(f.allowedAsked, ask)
	return job == f.job && f.allows != nil && f.allows(row, ask)
}

// jobSession is a session of one row of a job, on a gateway whose Dinely
// shows a token field and a password field that echo nothing.
func jobSession(t *testing.T, g *Gateway, row int) *Session {
	t.Helper()
	s := g.OpenSession(AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true, Job: "j1", Row: row})
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(context.Background(), ConnectRequest{Task: fmt.Sprintf("Row %d", row)}), StatusSettled)
	return s
}

// jobGateway is a gateway with fake jobs, every screen showing a token
// field and a password field that echo nothing, and the log it wrote.
func jobGateway(t *testing.T, opts ...func(*Options)) (*Gateway, *hookDev, *fakeJobs, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	g, hd := newHookGateway(t, append([]func(*Options){func(o *Options) {
		o.Policy = loadPolicy(t, t.TempDir())
		o.DataDir = t.TempDir()
		o.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}}, opts...)...)
	hd.setObserve(func(sc *screen.Screen) {
		sc.Elements = append(sc.Elements,
			screen.Element{Role: screen.RoleInput, Label: "Token", Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1000, W: 800, H: 120}},
			screen.Element{Role: screen.RoleInput, Label: "Password", Source: screen.SourceTree,
				States: []string{screen.StatePassword}, Bounds: screen.Rect{X: 100, Y: 1300, W: 800, H: 120}})
	})
	f := newFakeJobs()
	g.SetJobs(f)
	return g, hd, f, &logs
}
