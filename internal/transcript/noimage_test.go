package transcript

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// No picture's bytes are ever in a line, whatever the message: not as they
// are, not as base64 (what encoding a []byte gives), not in hex. A picture
// the person shared is a file, never in the JSONL; a screenshot of a result
// is not kept at all.
func checkNoPayload(t *testing.T, seed []byte, kinds []agent.Kind) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "transcripts")
	tr, err := Create(dir, testHeader())
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	// Every payload has a marker that no line of JSON could hold by
	// chance.
	payload := func(i int) []byte {
		return append([]byte("\x00PIC\xff\xfe#"+string(rune('a'+i%26))+"#"), seed...)
	}
	var payloads [][]byte
	shared := 0
	for i, k := range kinds {
		p := payload(i)
		payloads = append(payloads, p)
		images := []llm.ImageContent{{Data: p, MimeType: "image/png"}, {Data: p}}
		m := agent.Message{ID: "m" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Kind: k}
		switch k {
		case agent.KindAssistant:
			m.Message = llm.AssistantMessage{Content: []llm.Content{llm.TextContent{Text: "t"}}}
		case agent.KindToolResult:
			m.Message = llm.ToolResult("c", "", "t", false, images...)
		default:
			m.Message = llm.UserText("t", images...)
			shared += 2
		}
		if err := tr.Append(MessageEntry(m)); err != nil {
			t.Fatal(err)
		}
		// The entry as a line, too: not only the file.
		line, err := encode(MessageEntry(m))
		if err != nil {
			t.Fatal(err)
		}
		forbid(t, "the line of "+string(k), line, p)
	}
	tr.Close()
	file, err := os.ReadFile(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range payloads {
		forbid(t, "the file", file, p)
	}
	// What is in the files folder is the person's pictures only.
	entries, _ := os.ReadDir(filepath.Join(filepath.Dir(tr.Path()), tr.Header().ID+".files"))
	if len(entries) != shared {
		t.Errorf("%d picture files, want %d", len(entries), shared)
	}
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(tr.Path()), tr.Header().ID+".files", e.Name()))
		if !bytes.HasPrefix(b, []byte("\x00PIC\xff\xfe#")) {
			t.Errorf("%s is not a picture of the person's", e.Name())
		}
	}
	// And what Load gives back has no screenshot.
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range l.Snapshot.Messages {
		if m.Kind == agent.KindToolResult && len(m.Images()) > 0 || m.Kind == agent.KindAssistant && len(m.Images()) > 0 {
			t.Errorf("%s has pictures after Load", m.Kind)
		}
	}
}

func forbid(t *testing.T, where string, haystack, payload []byte) {
	t.Helper()
	for name, form := range map[string][]byte{
		"raw":    payload,
		"base64": []byte(base64.StdEncoding.EncodeToString(payload)),
		"url64":  []byte(base64.RawURLEncoding.EncodeToString(payload)),
		"hex":    []byte(hex.EncodeToString(payload)),
		"marker": []byte("PIC"),
	} {
		if name == "marker" {
			if bytes.Contains(haystack, form) {
				t.Errorf("%s holds the marker of a picture", where)
			}
			continue
		}
		if bytes.Contains(haystack, form) {
			t.Errorf("%s holds a picture's bytes (%s)", where, name)
		}
	}
}

var allKinds = []agent.Kind{agent.KindTask, agent.KindResume, agent.KindSaid, agent.KindGuide, agent.KindNote, agent.KindNudge,
	agent.KindAssistant, agent.KindToolResult, agent.KindSummary}

func FuzzNoImagePayload(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("hello"))
	f.Add([]byte("\"<&>\\\n"))
	f.Add(bytes.Repeat([]byte{0xff, 0x00}, 100))
	f.Fuzz(func(t *testing.T, seed []byte) {
		// The kinds follow the seed: any mix of them, in any order.
		var kinds []agent.Kind
		for i, b := range seed {
			kinds = append(kinds, allKinds[int(b)%len(allKinds)])
			if i > 12 {
				break
			}
		}
		kinds = append(kinds, allKinds...)
		checkNoPayload(t, seed, kinds)
	})
}

func TestNoImagePayloadProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 30 {
		seed := make([]byte, r.IntN(300))
		for i := range seed {
			seed[i] = byte(r.IntN(256))
		}
		var kinds []agent.Kind
		for range r.IntN(20) + 1 {
			kinds = append(kinds, allKinds[r.IntN(len(allKinds))])
		}
		checkNoPayload(t, seed, kinds)
	}
}

// An entry is never encoded with a picture's bytes, whichever way it is
// made.
func TestEntryNeverEncodesPictures(t *testing.T) {
	data := []byte("\x00PIC\xff\xfe#entry")
	e := Entry{Type: TypeMessage, Kind: agent.KindTask, ID: "m1", Text: "x", Pictures: []llm.ImageContent{{Data: data}}}
	line, err := encode(e)
	if err != nil {
		t.Fatal(err)
	}
	forbid(t, "the line", line, data)
	if strings.Contains(string(line), "Pictures") || strings.Contains(string(line), "Data") {
		t.Errorf("the line names a picture field: %s", line)
	}
}
