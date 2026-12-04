package harness

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/transcript"
)

// BenchmarkIndex reads a thousand conversations of forty messages each into
// the index, as the Runner does once as it starts (restore).
func BenchmarkIndex(b *testing.B) {
	dir := b.TempDir()
	start := time.Now().AddDate(0, -6, 0)
	text := strings.Repeat("Tapped “Place order”. The screen shows the cart. ", 10)
	for i := range 1000 {
		at := start.Add(time.Duration(i) * 4 * time.Hour)
		tr, err := transcript.Create(dir, transcript.Header{Created: at, Device: "pixel", Task: fmt.Sprintf("t%d", i), Words: "Reorder lunch"})
		if err != nil {
			b.Fatal(err)
		}
		for j := range 40 {
			kind := agent.KindToolResult
			if j%2 == 0 {
				kind = agent.KindAssistant
			}
			m := agent.Message{Kind: kind, ID: fmt.Sprintf("m%d", j), At: at.Add(time.Duration(j) * time.Second), Message: llm.UserText(text)}
			if err := tr.Append(transcript.MessageEntry(m)); err != nil {
				b.Fatal(err)
			}
		}
		if err := tr.Append(transcript.EndEntry(string(Done), "Ordered.", nil)); err != nil {
			b.Fatal(err)
		}
		tr.Close()
	}
	for b.Loop() {
		briefs, err := transcript.List(dir, time.Time{})
		if err != nil || len(briefs) != 1000 {
			b.Fatalf("%d briefs, %v", len(briefs), err)
		}
		x := newIndex()
		for _, br := range briefs {
			x.put(br)
		}
	}
}
