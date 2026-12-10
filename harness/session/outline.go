package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// Outline is a conversation as the person follows it: its stretches, the
// messages sent to it that the model read, and those that wait. It is read
// without rebuilding what the model read (Load).
type Outline struct {
	Info
	Stretches []Stretch
	// Said are the messages of the person and of agents (KindSaid) the model
	// read, in order, with their pictures' types but not their bytes.
	Said []agent.Message
	// Pending are the messages the model has not read, oldest first, with
	// their pictures. Returned are those a stop gave back to the person,
	// not yet taken.
	Pending  []agent.Message
	Returned []agent.Message
	// Switches are the changes of the model (TypeModel), in order.
	Switches []Switch
	// Context is the context of the last answer's request, as its usage
	// tells it; 0 when no answer told it since the latest compaction.
	Context int64
	// Compactions are the summaries of the conversation, in order.
	Compactions []Compaction
	// Calls are the model's tool calls that have a result, in the order of
	// their results.
	Calls []Call
	// App are the changes of the app's own state (TypeApp), in order.
	App []json.RawMessage `json:",omitempty"`
}

// Call is a tool call of the model's and its result.
type Call struct {
	// At is when the result came, Head its first line, and Error whether
	// the call failed.
	At    time.Time
	Call  ai.ToolCall
	Head  string
	Error bool
	// First is the first call of its answer, and Answer the rest of that
	// answer, its words and thinking, on the first call only. Asked is
	// when the answer came.
	First  bool
	Answer []ai.Content
	Asked  time.Time
}

// Compaction is a summary of the start of a conversation, as the outline
// tells it.
type Compaction struct {
	At           time.Time
	Reason       string
	TokensBefore int64
	// Tokens is what the summary's requests used, and Cost that usage in
	// US dollars when the model's prices are known.
	Tokens ai.Usage
	Cost   float64
}

// Switch is a change of the conversation's model.
type Switch struct {
	At    time.Time
	Model Model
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
	// Cost is that usage in US dollars, each turn priced with the model that
	// wrote it at its time; a model without prices adds nothing.
	Results int
	Tokens  ai.Usage
	Cost    float64
}

// ReadOutline reads the transcript at path, the whole file line by line.
// resolve gives a model of the transcript what is known of it, its cost
// among it.
func ReadOutline(path string, resolve func(ai.Model) ai.Model) (Outline, error) {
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
		// models are the conversation's models, by service and name, for
		// the price of each turn.
		models = map[[2]string]Model{}
		// asked are the calls that wait for their result, by id, with the
		// message of the answer that made them.
		asked = map[string]askedCall{}
		calls []askedCall
	)
	_, err = scan(f, func(line []byte) error {
		n++
		if err := is.line(line); err != nil {
			return err
		}
		if n == 1 {
			h := is.info.Header
			o.Stretches = []Stretch{{Started: h.Created, By: h.By, Opening: h.Words}}
			models[[2]string{h.Model.Provider, h.Model.ID}] = h.Model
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
		case TypeModel:
			models[[2]string{e.Model.Provider, e.Model.ID}] = *e.Model
			o.Switches = append(o.Switches, Switch{At: e.At, Model: *e.Model})
		case TypeMessage:
			cut.message(e)
			ids = append(ids, e.ID)
			switch e.Kind {
			case agent.KindSaid:
				m, err := messageOf(e)
				if err != nil {
					return fmt.Errorf("line %d: %w", n, err)
				}
				var images []ai.ImageContent
				for _, p := range e.Images {
					images = append(images, ai.ImageContent{MimeType: p.MIME})
				}
				if len(images) > 0 {
					m.Message = ai.UserText(e.Text, images...)
				}
				o.Said = append(o.Said, m)
				said[e.ID] = e.Text
			case agent.KindToolResult:
				cur.Results++
				if a, ok := asked[e.CallID]; ok {
					delete(asked, e.CallID)
					head, _, _ := strings.Cut(e.Text, "\n")
					a.At, a.Head, a.Error = e.At, head, e.Error
					calls = append(calls, a)
				}
			case agent.KindAssistant:
				var answer []ai.Content
				for _, b := range e.Content {
					switch b.(type) {
					case ai.TextContent, ai.ThinkingContent:
						answer = append(answer, b)
					}
				}
				first := true
				for _, b := range e.Content {
					if c, ok := b.(ai.ToolCall); ok {
						asked[c.ID] = askedCall{Call: Call{Call: c, First: first, Answer: answer, Asked: e.At}, msg: len(ids) - 1}
						first, answer = false, nil
					}
				}
				if e.Usage != nil {
					if e.Stop != ai.StopReasonError && e.Stop != ai.StopReasonAborted {
						o.Context = e.Usage.Input + e.Usage.Output + e.Usage.CacheRead + e.Usage.CacheWrite
					}
					cur.Tokens = addTokens(cur.Tokens, e.Usage.LLM())
					if cost, ok := ai.CalculateCost(resolve(fullModel(models, is.info.Model, e.Model).LLM()), e.At, e.Usage.LLM()); ok {
						cur.Cost += cost
					}
				}
			}
		case TypeCompaction:
			cut.message(Entry{Kind: agent.KindSummary})
			ids = append(ids, e.ID)
			o.Context = 0
			c := Compaction{At: e.At, Reason: e.Reason, TokensBefore: e.TokensBefore}
			if e.Usage != nil {
				c.Tokens = e.Usage.LLM()
				cur.Tokens = addTokens(cur.Tokens, c.Tokens)
				if cost, ok := ai.CalculateCost(resolve(fullModel(models, is.info.Model, e.Model).LLM()), e.At, c.Tokens); ok {
					c.Cost = cost
					cur.Cost += cost
				}
			}
			o.Compactions = append(o.Compactions, c)
		case TypeUsage:
			if e.Usage != nil {
				cur.Tokens = addTokens(cur.Tokens, e.Usage.LLM())
				if cost, ok := ai.CalculateCost(resolve(fullModel(models, is.info.Model, e.Model).LLM()), e.At, e.Usage.LLM()); ok {
					cur.Cost += cost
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
			queue.unqueued(e)
		case TypeApp:
			o.App = append(o.App, e.Details)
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
	for _, c := range calls {
		if c.msg < k {
			o.Calls = append(o.Calls, c.Call)
		}
	}
	pending, err := queue.pending(picturesDir(path))
	if err != nil {
		return Outline{}, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	returned, err := queue.returnedList(picturesDir(path))
	if err != nil {
		return Outline{}, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	o.Path, o.Pending, o.Returned = path, pending, returned
	return o, nil
}

// askedCall is a call of the outline and the index of its answer among the
// messages.
type askedCall struct {
	Call
	msg int
}

// fullModel is the model an entry names, as the conversation's models
// know it; the conversation's model when it names none.
func fullModel(models map[[2]string]Model, current Model, named *Model) Model {
	if named == nil {
		return current
	}
	if full, ok := models[[2]string{named.Provider, named.ID}]; ok {
		return full
	}
	return *named
}

func addTokens(a, b ai.Usage) ai.Usage {
	return ai.Usage{Input: a.Input + b.Input, Output: a.Output + b.Output,
		CacheRead: a.CacheRead + b.CacheRead, CacheWrite: a.CacheWrite + b.CacheWrite,
		TotalTokens: a.TotalTokens + b.TotalTokens}
}
