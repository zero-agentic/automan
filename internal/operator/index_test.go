package operator

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
)

// BenchmarkIndex reads a thousand conversations of forty messages each into
// the index, as the Runner does once as it starts (restore).
func BenchmarkIndex(b *testing.B) {
	dir := b.TempDir()
	start := time.Now().AddDate(0, -6, 0)
	text := strings.Repeat("Tapped “Place order”. The screen shows the cart. ", 10)
	for i := range 1000 {
		at := start.Add(time.Duration(i) * 4 * time.Hour)
		tr, err := session.Create(dir, session.Header{Created: at, Ref: fmt.Sprintf("t%d", i), Words: "Reorder lunch", Meta: meta{Device: "pixel"}.raw()})
		if err != nil {
			b.Fatal(err)
		}
		for j := range 40 {
			kind := agent.KindToolResult
			if j%2 == 0 {
				kind = agent.KindAssistant
			}
			m := agent.Message{Kind: kind, ID: fmt.Sprintf("m%d", j), At: at.Add(time.Duration(j) * time.Second), Message: ai.UserText(text)}
			if err := tr.Append(session.MessageEntry(m)); err != nil {
				b.Fatal(err)
			}
		}
		if err := tr.Append(session.EndEntry(string(runtime.Done), "Ordered.", nil)); err != nil {
			b.Fatal(err)
		}
		tr.Close()
	}
	for b.Loop() {
		briefs, err := session.List(dir, time.Time{})
		if err != nil || len(briefs) != 1000 {
			b.Fatalf("%d briefs, %v", len(briefs), err)
		}
		x := newIndex()
		for _, br := range briefs {
			x.put(briefOf(br))
		}
	}
}
