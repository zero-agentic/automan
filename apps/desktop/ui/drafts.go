package ui

import (
	"net/http"
	"slices"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
)

// A draft is what the person is writing to a conversation, kept per
// conversation so that words typed for one never go to another: the
// message, the passages of Automan's replies it quotes, what goes with the
// message (the current screen, pictures, and for a new conversation a
// schedule), the skills the conversation may use, the pending message being
// edited, and why the last send failed. A conversation that has not started
// yet has the draft of its phone's new conversation (newDraft).
type draft struct {
	key    string // the conversation's id, or newDraft's
	text   string
	quotes []string
	screen bool
	pics   []picture
	// files and pasted are files by path, and pasted text too long for the
	// message's words, where its conversation takes them (takes).
	files  []string
	pasted []string
	// skills are the person's skills the conversation may use as the menu
	// chose them: for a new conversation nil is every one that is on in
	// Settings; for one that exists nil is its own (Status.Skills), and a
	// list is a change on its way to it (skillsSeq counts them).
	skills    []string
	skillsSeq int
	// mode is the permission mode the person chose for a new conversation,
	// "" to follow Automan's or the default.
	mode policy.Mode
	// agent is the agent a new conversation without a phone runs; "" is
	// the first (assistantAgents).
	agent string
	// sched is when the task runs instead of now; its Task and Device are
	// filled in as it is saved.
	sched *schedule.Schedule
	// gen is bumped when a field empties, to start it afresh, and focus
	// moves the keyboard to the message's field once.
	gen   int
	focus bool
	err   string
	// again says Continue waits for the conversation to open.
	again bool
	// enter says Enter was pressed in the box since the last frame.
	enter bool
	// typedIn is what the box did when its words were last typed, typed.
	typedIn composerMode
	typed   string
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
	d.text, d.quotes, d.screen, d.pics, d.files, d.pasted, d.skills, d.mode, d.sched, d.err = "", nil, false, nil, nil, nil, nil, "", nil, ""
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

// extra is the screen, pictures, files and pasted text the message goes
// with.
func (d *draft) extra() operator.Extra {
	x := operator.Extra{Screen: d.screen, Files: slices.Clone(d.files), Pasted: slices.Clone(d.pasted)}
	for _, p := range d.pics {
		x.Images = append(x.Images, p.img)
	}
	return x
}

// words are the message, or with neither words nor quotes what it asks of
// the screen or pictures.
func (d *draft) words() string {
	switch {
	case strings.TrimSpace(d.text) != "" || len(d.quotes) > 0:
		return d.text
	case d.screen:
		return locales.AskScreenDefault()
	case len(d.pics) > 0:
		return locales.ComposerPicturesDefault()
	case len(d.files)+len(d.pasted) > 0:
		return locales.ComposerFilesDefault()
	}
	return d.text
}
