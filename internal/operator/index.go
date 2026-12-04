package operator

import (
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
)

// brief is a conversation of the index: its file's Brief and Automan's part
// of its header.
type brief struct {
	session.Brief
	meta
}

func briefOf(b session.Brief) brief { return brief{b, metaOf(b.Header)} }

// index is every conversation on disk, from its transcript's header and last
// line (brief). The Runner reads them all once, as it starts, and
// keeps the index up to date as it writes, so that nothing reads the folder
// again. A Runner without a transcripts folder (the phone cores) has an empty
// one.
type index struct {
	mu     sync.Mutex
	byID   map[string]brief  // by transcript id
	byTask map[string]string // a gateway task's transcript id
}

func newIndex() *index {
	return &index{byID: map[string]brief{}, byTask: map[string]string{}}
}

// put adds or replaces a conversation.
func (x *index) put(b brief) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.byID[b.ID] = b
	if b.Ref != "" {
		x.byTask[b.Ref] = b.ID
	}
}

// change changes the conversation id with f, if the index has it.
func (x *index) change(id string, f func(*brief)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if b, ok := x.byID[id]; ok {
		f(&b)
		x.byID[id] = b
	}
}

// ended says the conversation id ended a stretch.
func (x *index) ended(id string, end runtime.End, summary string, met *bool) {
	x.change(id, func(b *brief) {
		b.Last, b.Ended, b.End, b.Summary, b.Met = time.Now(), true, string(end), summary, met
	})
}

// continued says the conversation id runs again.
func (x *index) continued(id string) {
	x.change(id, func(b *brief) {
		b.Last, b.Ended, b.End, b.Summary, b.Met = time.Now(), false, "", "", nil
	})
}

func (x *index) remove(id string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if b, ok := x.byID[id]; ok && x.byTask[b.Ref] == id {
		delete(x.byTask, b.Ref)
	}
	delete(x.byID, id)
}

func (x *index) get(id string) (brief, bool) {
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
func (x *index) latest(device string) (brief, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out brief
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
func (x *index) unreached(device string) []brief {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []brief
	for _, b := range x.byID {
		if b.Device == device && b.Ref == "" && b.Job == "" {
			out = append(out, b)
		}
	}
	return out
}

// all returns every conversation.
func (x *index) all() []brief {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([]brief, 0, len(x.byID))
	for _, b := range x.byID {
		out = append(out, b)
	}
	return out
}
