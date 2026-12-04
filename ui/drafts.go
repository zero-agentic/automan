package ui

import (
	"net/http"
	"slices"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
)

// A draft is what the person is writing to a conversation, kept per
// conversation so that words typed for one never go to another: the
// message, the passages of Automan's replies it quotes, what goes with a
// new conversation's first message (the current screen, pictures, skills,
// a schedule), the pending message being edited, and why the last send
// failed. A conversation that has not started yet has the draft of its
// phone's new conversation (newDraft).
type draft struct {
	key    string // the conversation's id, or newDraft's
	text   string
	quotes []string
	screen bool
	pics   []picture
	skills []string // names, skills.MaxAsked at most
	// sched is when the task runs instead of now; its Task and Device are
	// filled in as it is saved.
	sched *schedule.Schedule
	// editID is the pending message being edited, and edit its words.
	editID, edit string
	// gen is bumped when a field empties, to start it afresh, and focus
	// moves the keyboard to the message's field once.
	gen   int
	focus bool
	err   string
	// again says Continue waits for the conversation to open.
	again bool
}

// picture is a picture added to a draft, and its thumbnail.
type picture struct {
	img operator.Image
	bmp *mg.Bitmap
}

// newDraft is the key of a phone's new conversation's draft.
func newDraft(device string) string { return "new:" + device }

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

// sent empties a draft whose message went: its words, what went with them
// and its error.
func (d *draft) sent() {
	d.text, d.quotes, d.screen, d.pics, d.skills, d.sched, d.err = "", nil, false, nil, nil, nil, ""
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

// toggleSkill adds a skill to the draft, or takes it out when it is there;
// past skills.MaxAsked it adds nothing.
func (d *draft) toggleSkill(name string) {
	if i := slices.Index(d.skills, name); i >= 0 {
		d.skills = slices.Delete(slices.Clone(d.skills), i, i+1)
	} else if len(d.skills) < skills.MaxAsked {
		d.skills = append(slices.Clone(d.skills), name)
	}
	d.focus = true
}

// loadPicture reads a file's bytes as a picture of the draft, off the main
// thread: one of a kind and size a task takes, decoded for its thumbnail.
// It returns why not when it is not.
func loadPicture(name string, data []byte) (picture, string) {
	im := operator.Image{Data: data, MIME: http.DetectContentType(data)}
	if _, err := (operator.Extra{Images: []operator.Image{im}}).Check(); err != nil {
		return picture{}, locales.ComposerPictureBad(name)
	}
	bmp, err := mg.DecodeBitmap(data)
	if err != nil {
		return picture{}, locales.ComposerPictureBad(name)
	}
	return picture{img: im, bmp: bmp}, ""
}

// addPictures adds pictures to the draft, operator.MaxImages at most, and
// says why one was not.
func (d *draft) addPictures(pics []picture, why string) {
	d.err = why
	for _, p := range pics {
		if len(d.pics) >= operator.MaxImages {
			d.err = locales.ComposerPicturesMax(operator.MaxImages)
			break
		}
		d.pics = append(slices.Clone(d.pics), p)
	}
	d.focus = true
}

// removePicture takes the i-th picture out of the draft.
func (d *draft) removePicture(i int) {
	if i >= 0 && i < len(d.pics) {
		d.pics = slices.Delete(slices.Clone(d.pics), i, i+1)
	}
}

// images are the draft's pictures as a task takes them.
func (d *draft) images() []operator.Image {
	var out []operator.Image
	for _, p := range d.pics {
		out = append(out, p.img)
	}
	return out
}
