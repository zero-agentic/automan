package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/gateway"
)

// ConnectJob is the one way a session gets a job and a row: its saved
// files go to the row's folder, a session of any other agent's saves in the
// phone's folder.
func TestConnectJobSavesInTheRowsFolder(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.DataDir = t.TempDir() })
	dir := h.g.FilesDir("pixel")
	connectJob := func(job string, row int) (*sdk.ClientSession, error) {
		st, ct := sdk.NewInMemoryTransports()
		if err := h.srv.ConnectJob(context.Background(), st, job, row); err != nil {
			return nil, err
		}
		cs, err := sdk.NewClient(&sdk.Implementation{Name: "automan", Version: "1.0"}, nil).Connect(context.Background(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cs, nil
	}
	save := func(cs *sdk.ClientSession) {
		t.Helper()
		if res := callResult(t, cs, "phone_connect", map[string]any{"task": "Row"}); res.IsError {
			t.Fatalf("connect: %s", textOf(res))
		}
		if res := callResult(t, cs, "phone_observe", map[string]any{"save": "shot.png"}); res.IsError {
			t.Fatalf("observe: %s", textOf(res))
		}
		callResult(t, cs, "phone_release", map[string]any{})
		cs.Close()
	}

	for _, c := range []struct {
		job  string
		row  int
		want string
	}{
		{"j1", 1, "jobs/j1/row-1/shot.png"},
		{"j1", 2, "jobs/j1/row-2/shot.png"},
	} {
		cs, err := connectJob(c.job, c.row)
		if err != nil {
			t.Fatal(err)
		}
		save(cs)
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c.want))); err != nil {
			t.Errorf("job %s row %d: %v", c.job, c.row, err)
		}
	}

	cs := h.builtin(t)
	save(cs)
	if _, err := os.Stat(filepath.Join(dir, "shot.png")); err != nil {
		t.Errorf("another session of Automan's: %v", err)
	}

	for _, c := range []struct {
		job string
		row int
	}{{"", 1}, {"j1", 0}} {
		if _, err := connectJob(c.job, c.row); err == nil {
			t.Errorf("ConnectJob(%q, %d) accepted", c.job, c.row)
		}
	}
}
