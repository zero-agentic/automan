package session

import (
	"errors"
	"io/fs"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// queue follows the messages sent to a conversation that the model has not
// read: the queued ids, less those that have a message and those taken
// back. These are sets, so the order of the entries does not matter: a
// message may be read before or after its queued entry is written.
type queue struct {
	order    []string
	msgs     map[string]agent.Message
	pictures map[string][]Picture
	gone     map[string]bool
}

func newQueue() *queue {
	return &queue{msgs: map[string]agent.Message{}, pictures: map[string][]Picture{}, gone: map[string]bool{}}
}

// queued adds the message of a TypeQueued entry, or edits its words.
func (q *queue) queued(e Entry) {
	m, ok := q.msgs[e.ID]
	if !ok {
		q.order = append(q.order, e.ID)
		m = agent.Message{ID: e.ID, Kind: agent.KindSaid, At: e.At, Details: e.Details}
		q.pictures[e.ID] = e.Images
	}
	m.From, m.Quotes = e.From, e.Quotes
	m.Message = ai.UserText(e.Text)
	q.msgs[e.ID] = m
}

// done says the messages ids were read or taken back.
func (q *queue) done(ids ...string) {
	for _, id := range ids {
		q.gone[id] = true
	}
}

// pending returns the messages that wait, in the order they were first
// queued, with their pictures read from the files folder: nil when none
// wait.
func (q *queue) pending(files string) ([]agent.Message, error) {
	var out []agent.Message
	for _, id := range q.order {
		if q.gone[id] {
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
