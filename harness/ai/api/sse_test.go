package api

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// chunks reads b at most n bytes at a time.
type chunks struct {
	b []byte
	n int
}

func (c *chunks) Read(p []byte) (int, error) {
	if len(c.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p[:min(len(p), c.n)], c.b)
	c.b = c.b[n:]
	return n, nil
}

func decodeSSE(t *testing.T, r io.Reader) []SSEEvent {
	t.Helper()
	var out []SSEEvent
	for ev, err := range SSE(r) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

// eachSplit checks that text gives want with every line ending and at
// every chunk size.
func eachSplit(t *testing.T, text string, want []SSEEvent) {
	t.Helper()
	for _, sep := range []string{"\n", "\r\n", "\r"} {
		b := []byte(strings.ReplaceAll(text, "\n", sep))
		for n := 1; n <= len(b); n++ {
			if got := decodeSSE(t, &chunks{b, n}); !reflect.DeepEqual(got, want) {
				t.Fatalf("line end %q, chunks of %d:\n got %q\nwant %q", sep, n, got, want)
			}
		}
	}
}

func TestSSE(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []SSEEvent
	}{{
		name: "comments, multi-line data and a last event without a blank line",
		text: ": keepalive\nevent: delta\ndata: {\"a\":\ndata:  \"é\"}\n\ndata: tail",
		want: []SSEEvent{{Event: "delta", Data: "{\"a\":\n \"é\"}"}, {Data: "tail"}},
	}, {
		name: "an empty event name is not carried on",
		text: "event:\n\ndata: x\n\n",
		want: []SSEEvent{{Data: "x"}},
	}, {
		name: "a comment alone is no event",
		text: ": ping\n\n: ping\n\ndata: x\n\n",
		want: []SSEEvent{{Data: "x"}},
	}, {
		name: "an event without data",
		text: "event: ping\n\n",
		want: []SSEEvent{{Event: "ping"}},
	}, {
		name: "the id stays until another",
		text: "id: 7\ndata: a\n\ndata: b\n\nid\ndata: c\n\n",
		want: []SSEEvent{{Data: "a", ID: "7"}, {Data: "b", ID: "7"}, {Data: "c"}},
	}, {
		name: "fields without a colon, without a space, and unknown",
		text: "data\ndata:x\nretry: 3000\nfoo: bar\n\n",
		want: []SSEEvent{{Data: "\nx"}},
	}, {
		name: "a byte order mark",
		text: "\uFEFFdata: x\n\n",
		want: []SSEEvent{{Data: "x"}},
	}, {
		name: "blank lines only",
		text: "\n\n\n",
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { eachSplit(t, tt.text, tt.want) })
	}
}

func TestSSECRLFAcrossReads(t *testing.T) {
	r := io.MultiReader(strings.NewReader("data: a\r"), strings.NewReader("\ndata: b\r\n\r\n"))
	want := []SSEEvent{{Data: "a\nb"}}
	if got := decodeSSE(t, r); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSSEReadError(t *testing.T) {
	boom := errors.New("connection reset")
	r := io.MultiReader(strings.NewReader("data: a\n\ndata: b\n"), &failing{boom})
	var got []SSEEvent
	var gotErr error
	for ev, err := range SSE(r) {
		if err != nil {
			gotErr = err
			continue
		}
		got = append(got, ev)
	}
	if want := []SSEEvent{{Data: "a"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("events %q, want %q: an unended event is dropped on a failed read", got, want)
	}
	if gotErr != boom {
		t.Errorf("error %v, want %v", gotErr, boom)
	}
}

func TestSSEStops(t *testing.T) {
	n := 0
	for range SSE(strings.NewReader("data: a\n\ndata: b\n\ndata: c")) {
		n++
		break
	}
	if n != 1 {
		t.Fatalf("%d events after break", n)
	}
}

type failing struct{ err error }

func (f *failing) Read([]byte) (int, error) { return 0, f.err }

// TestSSEFixtures decodes each API's event sequences at every split, and
// checks every data is JSON (or Chat Completions' [DONE]) whose type is
// the event's name.
func TestSSEFixtures(t *testing.T) {
	files, err := filepath.Glob("testdata/sse/*.sse")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			text := string(b)
			if strings.Contains(text, "\r") {
				t.Fatal("a fixture's lines end with LF")
			}
			want := decodeSSE(t, strings.NewReader(text))
			n := 0
			for line := range strings.Lines(text) {
				if strings.HasPrefix(line, "data:") {
					n++
				}
			}
			if len(want) != n {
				t.Fatalf("%d events, want one per data line, %d", len(want), n)
			}
			for _, ev := range want {
				if ev.Data == "[DONE]" && ev.Event == "" {
					continue
				}
				var v struct{ Type string }
				if err := json.Unmarshal([]byte(ev.Data), &v); err != nil {
					t.Fatalf("%s: %v", ev.Data, err)
				}
				if v.Type != ev.Event {
					t.Fatalf("event %q with data of type %q", ev.Event, v.Type)
				}
			}
			eachSplit(t, text, want)
		})
	}
}
