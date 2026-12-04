package transcript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// Outline is a conversation as the person follows it: its stretches, the
// messages sent to it that the model read, and those that wait. It is read
// without rebuilding what the model read (Load).
type Outline struct {
	Info
	Stretches []Stretch
	// Said are the messages of the person and of agents (KindSaid) the model
	// read, in order.
	Said []agent.Message
	// Pending are the messages the model has not read, oldest first.
	Pending []agent.Message
}

// Stretch is one run of the model in a conversation: the start, or a
// continue.
type Stretch struct {
	Started time.Time
	// By is the agent that started or continued it, empty for the person.
	By string
	// Opening is what it began with: the task's words for the first, the
	// words of the messages that continued it for the others.
	Opening string
	// Ended is zero for a stretch with no end (running, or cut off).
	Ended   time.Time
	End     string
	Summary string
	Met     *bool
	// Results counts the tool results, and Tokens sums the model's usage.
	Results int
	Tokens  llm.Tokens
}

// ReadOutline reads the transcript at path, the whole file line by line.
func ReadOutline(path string) (Outline, error) {
	f, err := os.Open(path)
	if err != nil {
		return Outline{}, err
	}
	defer f.Close()
	var (
		o      Outline
		is     infoScan
		queue  = newQueue()
		cut    = newCutTurn()
		ids    []string // of the messages, in order
		said   = map[string]string{}
		opened bool // the current stretch's first send was seen
		n      int
	)
	_, err = scan(f, func(line []byte) error {
		n++
		if err := is.line(line); err != nil {
			return err
		}
		if n == 1 {
			h := is.info.Header
			o.Stretches = []Stretch{{Started: h.Created, By: h.By, Opening: h.Words}}
			opened = true
			return nil
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		cur := &o.Stretches[len(o.Stretches)-1]
		switch e.Type {
		case TypeStretch:
			o.Stretches = append(o.Stretches, Stretch{Started: e.At, By: e.By})
			opened = false
		case TypeMessage:
			cut.message(e)
			ids = append(ids, e.ID)
			switch e.Kind {
			case agent.KindSaid:
				m, err := messageOf(e)
				if err != nil {
					return fmt.Errorf("line %d: %w", n, err)
				}
				o.Said = append(o.Said, m)
				said[e.ID] = e.Text
			case agent.KindToolResult:
				cur.Results++
			case agent.KindAssistant:
				if e.Usage != nil {
					cur.Tokens = addTokens(cur.Tokens, e.Usage.Tokens())
				}
			}
		case TypeSend:
			if !opened {
				opened = true
				var words []string
				for _, id := range e.Parts {
					if t := said[id]; t != "" {
						words = append(words, t)
					}
				}
				cur.Opening = strings.Join(words, "\n\n")
			}
		case TypeQueued:
			queue.queued(e)
		case TypeUnqueued:
			queue.done(e.IDs...)
		case TypeEnd:
			cur.Ended, cur.End, cur.Summary, cur.Met = e.At, e.End, e.Summary, e.Met
		}
		return nil
	})
	if err == nil {
		o.Info, err = is.done()
	}
	if err != nil {
		return Outline{}, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	// As Load: the model read the messages the conversation keeps.
	k := cut.kept()
	queue.done(ids[:k]...)
	o.Said = slices.DeleteFunc(o.Said, func(m agent.Message) bool { return slices.Contains(ids[k:], m.ID) })
	o.Path, o.Pending = path, queue.pending()
	return o, nil
}

func addTokens(a, b llm.Tokens) llm.Tokens {
	return llm.Tokens{Input: a.Input + b.Input, Output: a.Output + b.Output,
		CacheRead: a.CacheRead + b.CacheRead, CacheWrite: a.CacheWrite + b.CacheWrite}
}
