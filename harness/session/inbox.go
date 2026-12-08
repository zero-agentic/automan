package session

import (
	"errors"
	"io/fs"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// queue follows the messages sent to a conversation that the model has not
// read: the queued ids, less those that have a message and those that left
// their queue, and the messages returned to the person and not yet taken.
// These are sets, so the order of the entries does not matter: a message
// may be read before or after its queued entry is written.
type queue struct {
	order    []string
	msgs     map[string]agent.Message
	pictures map[string][]Picture
	gone     map[string]bool
	returned map[string]bool
}

func newQueue() *queue {
	return &queue{msgs: map[string]agent.Message{}, pictures: map[string][]Picture{}, gone: map[string]bool{}, returned: map[string]bool{}}
}

// queued adds the message of a TypeQueued entry.
func (q *queue) queued(e Entry) {
	if _, ok := q.msgs[e.ID]; ok {
		return
	}
	q.order = append(q.order, e.ID)
	q.msgs[e.ID] = agent.Message{ID: e.ID, Kind: agent.KindSaid, At: e.At, Details: e.Details, From: e.From, Quotes: e.Quotes,
		Message: ai.UserText(e.Text)}
	q.pictures[e.ID] = e.Images
}

// unqueued follows a TypeUnqueued entry.
func (q *queue) unqueued(e Entry) {
	for _, id := range e.IDs {
		q.gone[id] = true
		q.returned[id] = e.Reason == ReasonReturned
	}
}

// done says the messages ids were read.
func (q *queue) done(ids ...string) {
	for _, id := range ids {
		q.gone[id] = true
		q.returned[id] = false
	}
}

// pending returns the messages that wait, in the order they were first
// queued, with their pictures read from the files folder: nil when none
// wait.
func (q *queue) pending(files string) ([]agent.Message, error) {
	return q.list(files, func(id string) bool { return !q.gone[id] })
}

// returnedList returns the messages returned and not taken, as pending
// does.
func (q *queue) returnedList(files string) ([]agent.Message, error) {
	return q.list(files, func(id string) bool { return q.returned[id] })
}

func (q *queue) list(files string, keep func(id string) bool) ([]agent.Message, error) {
	var out []agent.Message
	for _, id := range q.order {
		if !keep(id) {
			continue
		}
		m := q.msgs[id]
		var images []ai.ImageContent
		for _, p := range q.pictures[id] {
			data, err := readPicture(files, p.File)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				continue
			case err != nil:
				return nil, err
			}
			images = append(images, ai.ImageContent{Data: data, MimeType: p.MIME})
		}
		if len(images) > 0 {
			m.Message = ai.UserText(m.Text(), images...)
		}
		out = append(out, m)
	}
	return out, nil
}
