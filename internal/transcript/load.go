package transcript

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// Loaded is a transcript read back, with what agent.Config.Snapshot needs
// to go on from it.
type Loaded struct {
	Info
	// Snapshot is the conversation: the wire with its Cleared and Dropped
	// marks, the id of each wire message, the log, NoImages, and the
	// header's session.
	//
	// It holds no picture a tool returned (a transcript has none) and no
	// turn the crash cut in two: when the last turn of the model made calls
	// that were not all answered, the turn and everything after it is left
	// out, so that the conversation ends at a result or at the person's
	// message, and the next request is valid.
	Snapshot agent.Snapshot
	// Unsent are the messages of the person's kinds (guide, note, nudge,
	// said, ...) that no send took: they were added after the last
	// request. They are also in Snapshot.Messages; the harness passes them
	// to Run, or drops them.
	Unsent []agent.Message
	// Lost names the pictures of the person's that were in the transcript's
	// entries but not in its files.
	Lost []string
}

// logEntry is a message of the log with what Load needs to finish it.
type logEntry struct {
	msg      agent.Message
	pictures []Picture
	send     string // the wire id of the send that took it, if one did
}

// wireEntry is a message of the wire: one a message of the log made as it
// is (an assistant or tool message), or a send, composed at the end.
type wireEntry struct {
	id    string
	log   int   // the log index of the message, -1 for a send
	parts []int // for a send, the log indexes of its parts
}

// Load reads the transcript at path (the whole file, line by line) and
// rebuilds the conversation. compose makes the user message of a send from
// its parts, as agent.Config.Compose does; nil is its default (the parts'
// texts joined with a blank line, their pictures, Role llm.RoleUser). The
// pictures of the person's that are in the files come back with their bytes,
// except those of a message a clear took out of the conversation: those
// are as agent leaves them, the type without the bytes.
func Load(path string, compose func([]agent.Message) llm.Message) (*Loaded, error) {
	if compose == nil {
		compose = composeDefault
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var (
		is       infoScan
		log      []logEntry
		byID     = map[string]int{}
		wire     []wireEntry
		pending  []int
		cleared  = map[string]bool{}
		dropped  = map[string]bool{}
		noImages bool
	)
	n := 0
	_, err = scan(f, func(line []byte) error {
		n++
		if err := is.line(line); err != nil {
			return err
		}
		if n == 1 {
			return nil
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		switch e.Type {
		case TypeMessage:
			m, err := messageOf(e)
			if err != nil {
				return fmt.Errorf("line %d: %w", n, err)
			}
			if _, dup := byID[e.ID]; dup {
				return fmt.Errorf("line %d: message id %s again", n, e.ID)
			}
			byID[e.ID] = len(log)
			log = append(log, logEntry{msg: m, pictures: e.Images})
			switch e.Kind {
			case agent.KindAssistant, agent.KindToolResult:
				wire = append(wire, wireEntry{id: e.ID, log: len(log) - 1})
			default:
				pending = append(pending, len(log)-1)
			}
		case TypeSend:
			w := wireEntry{id: e.ID, log: -1}
			for _, id := range e.Parts {
				i, ok := byID[id]
				if !ok {
					return fmt.Errorf("line %d: send of the unknown message %s", n, id)
				}
				w.parts = append(w.parts, i)
				log[i].send = e.ID
				pending = slices.DeleteFunc(pending, func(p int) bool { return p == i })
			}
			wire = append(wire, w)
		case TypeClear:
			for _, id := range e.IDs {
				cleared[id] = true
			}
		case TypeState:
			noImages = noImages || e.NoImages
			for _, id := range e.Dropped {
				dropped[id] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	info, err := is.done()
	if err != nil {
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	info.Path = path
	l := &Loaded{Info: info}

	// A turn the crash cut in two goes, with what follows it.
	if i := lastAssistant(wire, log); i >= 0 {
		answered := map[string]bool{}
		for _, w := range wire[i+1:] {
			if w.log >= 0 && log[w.log].msg.Kind == agent.KindToolResult {
				answered[log[w.log].msg.CallID] = true
			}
		}
		for _, c := range log[wire[i].log].msg.Calls {
			if !answered[c.ID] {
				cut := wire[i].log
				wire = wire[:i]
				log = log[:cut]
				pending = slices.DeleteFunc(pending, func(p int) bool { return p >= cut })
				break
			}
		}
	}

	// The pictures, and the marks.
	files := filesDir(path)
	for i := range log {
		le := &log[i]
		free := le.send != "" && cleared[le.send]
		for _, p := range le.pictures {
			im := llm.Image{MIME: p.MIME}
			if !free {
				data, err := readPicture(files, p.File)
				switch {
				case errors.Is(err, fs.ErrNotExist):
					l.Lost = append(l.Lost, p.File)
					continue
				case err != nil:
					return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
				}
				im.Data = data
			}
			le.msg.Images = append(le.msg.Images, im)
		}
		le.msg.Cleared, le.msg.Dropped = cleared[le.msg.ID], dropped[le.msg.ID]
	}
	snap := agent.Snapshot{NoImages: noImages, Session: info.Header.Session}
	for _, w := range wire {
		var m llm.Message
		if w.log >= 0 {
			m = log[w.log].msg.Message
		} else {
			var parts []agent.Message
			for _, p := range w.parts {
				parts = append(parts, log[p].msg)
			}
			m = compose(parts)
			if m.Role == "" {
				m.Role = llm.RoleUser
			}
		}
		m.Cleared, m.Dropped = m.Cleared || cleared[w.id], m.Dropped || dropped[w.id]
		snap.Wire = append(snap.Wire, m)
		snap.IDs = append(snap.IDs, w.id)
	}
	for _, le := range log {
		snap.Messages = append(snap.Messages, le.msg)
	}
	for _, p := range pending {
		l.Unsent = append(l.Unsent, log[p].msg)
	}
	l.Snapshot = snap
	return l, nil
}

// lastAssistant is the index in wire of the model's last turn, -1 if none.
func lastAssistant(wire []wireEntry, log []logEntry) int {
	for i := len(wire) - 1; i >= 0; i-- {
		if wire[i].log >= 0 && log[wire[i].log].msg.Kind == agent.KindAssistant {
			return i
		}
	}
	return -1
}

// messageOf is the message of a message entry, without its pictures.
func messageOf(e Entry) (agent.Message, error) {
	m := agent.Message{ID: e.ID, Kind: e.Kind, From: e.From, At: e.At, Quotes: e.Quotes}
	m.Text = e.Text
	switch e.Kind {
	case agent.KindAssistant:
		m.Role, m.Raw, m.API = llm.RoleAssistant, e.Raw, e.API
		for _, c := range e.Calls {
			m.Calls = append(m.Calls, llm.Call{ID: c.ID, Name: c.Name, Args: c.Args, Bad: c.Bad})
		}
	case agent.KindToolResult:
		m.Role, m.CallID, m.IsError = llm.RoleTool, e.CallID, e.Error
	case agent.KindTask, agent.KindResume, agent.KindSaid, agent.KindGuide, agent.KindNote, agent.KindNudge, agent.KindSummary:
		m.Role = llm.RoleUser
	default:
		return m, fmt.Errorf("unknown kind %q", e.Kind)
	}
	return m, nil
}

func readPicture(dir, name string) ([]byte, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == ".." {
		return nil, fmt.Errorf("bad picture name %q", name)
	}
	return os.ReadFile(filepath.Join(dir, name))
}

// composeDefault is agent.Config.Compose's default.
func composeDefault(parts []agent.Message) llm.Message {
	m := llm.Message{Role: llm.RoleUser}
	var texts []string
	for _, p := range parts {
		if p.Text != "" {
			texts = append(texts, p.Text)
		}
		m.Images = append(m.Images, p.Images...)
	}
	m.Text = strings.Join(texts, "\n\n")
	return m
}
