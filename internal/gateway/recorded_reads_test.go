package gateway

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/golden"
	"github.com/zero-agentic/automan/internal/screen"
)

const recordToken = "tok_live_9f2c1d77ab"

// recordedResult is what an agent's call returned, and the form of it a
// transcript keeps, as text.
// elapsed is the time a wait took in a result's message, which the clock
// decides: 0 ms on one computer, 1 ms on another.
var elapsed = regexp.MustCompile(` after [0-9]+ ms`)

func recordedResult(b *bytes.Buffer, name string, r *Result) {
	fmt.Fprintf(b, "=== %s\n", name)
	write := func(head string, r *Result) {
		msg := elapsed.ReplaceAllString(r.Message, " after … ms")
		fmt.Fprintf(b, "--- %s: status %q error %q secret %v\n%s\n", head, r.Status, r.Error, r.Secret, msg)
		if r.Screen != nil && r.Full {
			fmt.Fprintf(b, "%s\n", r.Screen.Render())
		}
		for _, l := range r.Diff {
			fmt.Fprintf(b, "%s\n", l)
		}
		if r.Scan != nil {
			fmt.Fprintf(b, "%s\n", scanText(r.Scan))
		}
		if r.Matched != nil {
			fmt.Fprintf(b, "matched %v\n", *r.Matched)
		}
	}
	write("result", r)
	if r.Kept != nil {
		write("kept", r.Kept)
	}
}

// A session with no job reads, and history keeps, exactly what is recorded
// in testdata/reads.txt: a password field, a one-time code and an ordinary
// field holding a token, typed and read back, a notification that holds
// the code and the token, a wait and a list read. A job's masking must
// leave all of this as it is (go test ./internal/gateway -run
// TestRecordedReads -update).
func TestRecordedReads(t *testing.T) {
	ctx := context.Background()
	g, hd := newHookGateway(t, func(o *Options) {
		o.Policy = loadPolicy(t, t.TempDir())
		o.DataDir = t.TempDir()
	})
	hd.setObserve(func(sc *screen.Screen) {
		if sc.App.ID != demo.Dinely {
			return
		}
		field := func(label string, y int, text string, states ...string) screen.Element {
			e := screen.Element{Role: screen.RoleInput, Label: label, States: states, Source: screen.SourceTree,
				Bounds: screen.Rect{X: 100, Y: y, W: 800, H: 120}}
			if typed(hd, text) {
				e.Label, e.Content = label+", "+text, text
			}
			return e
		}
		sc.Elements = append(sc.Elements,
			field("Token", 1000, recordToken),
			field("Verification code", 1150, leakCode),
			screen.Element{Role: screen.RoleInput, Label: "Password", Source: screen.SourceTree,
				States: []string{screen.StatePassword}, Bounds: screen.Rect{X: 100, Y: 1300, W: 800, H: 120}})
	})
	if err := g.Policy().SetHideCodes(true); err != nil {
		t.Fatal(err)
	}
	if err := g.Policy().SetVirtualCredentials(true); err != nil {
		t.Fatal(err)
	}
	hd.SetVirtual(true)

	var rec bytes.Buffer
	s := pilotSession(t, g, "Sign in to the test account")
	recordedResult(&rec, "launch", s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}))
	hd.Notify("Chatter", "Your code is "+leakCode+", token "+recordToken)
	obs := s.Observe(ctx, ObserveRequest{})
	recordedResult(&rec, "observe", obs)
	for _, f := range []struct{ label, text string }{{"Token", recordToken}, {"Verification code", leakCode}, {"Password", leakPassword}} {
		obs = s.Observe(ctx, ObserveRequest{})
		recordedResult(&rec, "type "+f.label,
			s.Act(ctx, Call{Intent: "Type " + f.text + " into " + f.label}, Action{Tool: "type", Ref: ref(t, obs, f.label), Text: f.text}))
	}
	recordedResult(&rec, "observe after typing", s.Observe(ctx, ObserveRequest{}))
	recordedResult(&rec, "wait_for the token", s.WaitFor(ctx, WaitForRequest{Text: recordToken, TimeoutMS: 200}))
	recordedResult(&rec, "read_list", s.ReadList(ctx, ReadListRequest{Area: &screen.Rect{X: 0, Y: 900, W: 1080, H: 900}, MaxScreens: 1}))
	s.Release(ctx, ReleaseRequest{})
	g.Flush()

	tasks, err := g.History(ctx, HistoryQuery{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("history: %v %v", tasks, err)
	}
	steps, err := g.store.Steps(ctx, tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range steps {
		fmt.Fprintf(&rec, "=== history step %d %s\ntext %s\nargs %s\nintent %s\nstatus %s\n%s\n",
			st.Index, st.Tool, st.Text, st.Args, st.Intent, st.Status, st.ScreenText)
	}

	const file = "testdata/reads.txt"
	if *golden.Update {
		if err := os.WriteFile(file, rec.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.String(); got != string(want) {
		t.Errorf("a read or its history changed from %s (-update rewrites it):\n%s", file, firstDifference(string(want), got))
	}
}

// firstDifference is the lines around where a and b first differ.
func firstDifference(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return fmt.Sprintf("line %d\nwant: %s\n got: %s", i+1, x, y)
		}
	}
	return ""
}
