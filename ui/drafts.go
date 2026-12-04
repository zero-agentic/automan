package ui

import "slices"

// A draft is what the person is writing to a conversation, kept per
// conversation so that words typed for one never go to another: the
// message, the passages of Automan's replies it quotes, whether it asks
// about the screen, the pending message being edited, and why the last
// send failed. A conversation that has not started yet has the draft of
// its phone's new conversation (newDraft).
type draft struct {
	key    string // the conversation's id, or newDraft's
	text   string
	quotes []string
	screen bool
	// editID is the pending message being edited, and edit its words.
	editID, edit string
	// gen is bumped when a field empties, to start it afresh, and focus
	// moves the keyboard to the message's field once.
	gen   int
	focus bool
	err   string
}

// newDraft is the key of a phone's new conversation's draft.
func newDraft(device string) string { return "new:" + device }

// draftKey is the key of the draft of a conversation, or of the phone's new
// conversation when conv is empty.
func draftKey(conv, device string) string {
	if conv == "" {
		return newDraft(device)
	}
	return conv
}

// draftOf is the draft under key, made when there is none.
func (a *app) draftOf(key string) *draft {
	if a.drafts == nil {
		a.drafts = map[string]*draft{}
	}
	d := a.drafts[key]
	if d == nil {
		d = &draft{key: key}
		a.drafts[key] = d
	}
	return d
}

// sent empties a draft whose message went: its words, quotes and error.
func (d *draft) sent() {
	d.text, d.quotes, d.screen, d.err = "", nil, false, ""
	d.gen++
}

// quote adds a passage to the draft's quotes unless it is there already,
// and moves the keyboard to its field for the words that go with it.
func (d *draft) quote(q string) {
	if q != "" && !slices.Contains(d.quotes, q) {
		d.quotes = append(slices.Clone(d.quotes), q)
	}
	d.focus = true
}

// unquote takes a passage out of the draft's quotes.
func (d *draft) unquote(q string) {
	if i := slices.Index(d.quotes, q); i >= 0 {
		d.quotes = slices.Delete(slices.Clone(d.quotes), i, i+1)
	}
}
