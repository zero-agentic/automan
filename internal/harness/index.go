package harness

import (
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/transcript"
)

// index is every conversation on disk, from its transcript's header and last
// line (transcript.Brief). The Runner reads them all once, as it starts, and
// keeps the index up to date as it writes, so that nothing reads the folder
// again. A Runner without a transcripts folder (the phone cores) has an empty
// one.
type index struct {
	mu     sync.Mutex
	byID   map[string]transcript.Brief // by transcript id
	byTask map[string]string           // a gateway task's transcript id
}

func newIndex() *index {
	return &index{byID: map[string]transcript.Brief{}, byTask: map[string]string{}}
}

// put adds or replaces a conversation.
func (x *index) put(b transcript.Brief) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.byID[b.ID] = b
	if b.Task != "" {
		x.byTask[b.Task] = b.ID
	}
}

// change changes the conversation id with f, if the index has it.
func (x *index) change(id string, f func(*transcript.Brief)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if b, ok := x.byID[id]; ok {
		f(&b)
		x.byID[id] = b
	}
}

// ended says the conversation id ended a stretch.
func (x *index) ended(id string, end End, summary string, met *bool) {
	x.change(id, func(b *transcript.Brief) {
		b.Last, b.Ended, b.End, b.Summary, b.Met = time.Now(), true, string(end), summary, met
	})
}

// continued says the conversation id runs again.
func (x *index) continued(id string) {
	x.change(id, func(b *transcript.Brief) {
		b.Last, b.Ended, b.End, b.Summary, b.Met = time.Now(), false, "", "", nil
	})
}

func (x *index) remove(id string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if b, ok := x.byID[id]; ok && x.byTask[b.Task] == id {
		delete(x.byTask, b.Task)
	}
	delete(x.byID, id)
}

func (x *index) get(id string) (transcript.Brief, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	b, ok := x.byID[id]
	return b, ok
}

// of returns the conversation that runs as the gateway's task.
func (x *index) of(task string) (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	id, ok := x.byTask[task]
	return id, ok
}

// latest returns the conversation of a phone that changed last, rows of
// batch jobs left out.
func (x *index) latest(device string) (transcript.Brief, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out transcript.Brief
	found := false
	for _, b := range x.byID {
		if b.Device == device && b.Job == "" && (!found || b.Last.After(out.Last)) {
			out, found = b, true
		}
	}
	return out, found
}

// unreached returns a phone's conversations with no task of the gateway's,
// rows of batch jobs left out.
func (x *index) unreached(device string) []transcript.Brief {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []transcript.Brief
	for _, b := range x.byID {
		if b.Device == device && b.Task == "" && b.Job == "" {
			out = append(out, b)
		}
	}
	return out
}

// all returns every conversation.
func (x *index) all() []transcript.Brief {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([]transcript.Brief, 0, len(x.byID))
	for _, b := range x.byID {
		out = append(out, b)
	}
	return out
}
