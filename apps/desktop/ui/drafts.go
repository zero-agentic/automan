package ui

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp" // ui.DecodeBitmap decodes WebP thumbnails

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
)

// A draft is what the person is writing to a conversation, kept per
// conversation so that words typed for one never go to another: the
// message, the passages of Automan's replies it quotes, what goes with the
// message (the current screen, pictures, files and long pasted text), the
// skills and the mode a new conversation starts with, and why the last
// send failed. A conversation that has not started yet has the draft of
// its phone's new conversation (newDraft). Drafts are the app's: the
// thread's Quote and the panel's New conversation write them too.
type draft struct {
	key    string // the conversation's id, or newDraft's
	text   *mg.Signal[string]
	quotes *mg.Signal[[]string]
	screen *mg.Signal[bool]
	pics   *mg.Signal[[]picture]
	// files and pasted are files by path, and pasted text too long for the
	// message's words, where its conversation takes them (takes).
	files  *mg.Signal[[]string]
	pasted *mg.Signal[[]string]
	// skills are the person's skills the conversation may use as the menu
	// chose them: for a new conversation nil is every one that is on in
	// Settings; for one that exists nil is its own (Status.Skills), and a
	// list is a change on its way to it.
	skills *mg.Signal[[]string]
	// mode is the permission mode the person chose for a new conversation,
	// "" to follow Automan's or the default.
	mode *mg.Signal[policy.Mode]
	// agent is the agent a new conversation without a phone runs; "" is
	// the first (operator.AssistantAgents).
	agent *mg.Signal[string]
	// sched is when a new conversation on a phone is scheduled to run; nil
	// to start it now.
	sched *mg.Signal[*schedule.Schedule]
	// focus asks the box for the keyboard, once it shows.
	focus *mg.Signal[bool]
	err   *mg.Signal[string]
	// again says Continue waits for the conversation to open.
	again bool
}

// picture is a picture added to a draft, and its thumbnail.
type picture struct {
	id  int64
	img operator.Image
	bmp *mg.Bitmap
}

// newDraft is the key of a phone's new conversation's draft.
func newDraft(device string) string { return "new:" + device }

// draftOf is the draft under key, made when there is none.
func (a *app) draftOf(key string) *draft {
	d := a.drafts[key]
	if d == nil {
		d = &draft{key: key, text: mg.NewSignal(""), quotes: mg.NewSignalFunc([]string(nil), slices.Equal),
			screen: mg.NewSignal(false), pics: mg.NewSignalFunc([]picture(nil), nil),
			files: mg.NewSignalFunc([]string(nil), slices.Equal), pasted: mg.NewSignalFunc([]string(nil), slices.Equal),
			skills: mg.NewSignalFunc([]string(nil), sameSkills), mode: mg.NewSignal[policy.Mode](""), agent: mg.NewSignal(""),
			sched: mg.NewSignalFunc[*schedule.Schedule](nil, func(x, y *schedule.Schedule) bool { return reflect.DeepEqual(x, y) }),
			focus: mg.NewSignal(false), err: mg.NewSignal("")}
		a.drafts[key] = d
	}
	return d
}

// sameSkills tells a choice of no skill from none made.
func sameSkills(a, b []string) bool { return (a == nil) == (b == nil) && slices.Equal(a, b) }

// sent empties a draft whose message went: its words, what went with them
// and its error.
func (d *draft) sent() {
	d.text.Set("")
	d.quotes.Set(nil)
	d.screen.Set(false)
	d.pics.Set(nil)
	d.files.Set(nil)
	d.pasted.Set(nil)
	d.skills.Set(nil)
	d.err.Set("")
	d.mode.Set("")
	d.sched.Set(nil)
}

// quote adds a passage to the draft's quotes unless it is there already,
// and moves the keyboard to its field for the words that go with it.
func (d *draft) quote(q string) {
	if q != "" && !slices.Contains(d.quotes.Peek(), q) {
		d.quotes.Set(append(slices.Clone(d.quotes.Peek()), q))
	}
	d.focus.Set(true)
}

// unquote takes a passage out of the draft's quotes.
func (d *draft) unquote(q string) {
	if i := slices.Index(d.quotes.Peek(), q); i >= 0 {
		d.quotes.Set(slices.Delete(slices.Clone(d.quotes.Peek()), i, i+1))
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
	bmp, _ := mg.DecodeBitmap(data)
	return picture{id: pictureSeq.Add(1), img: im, bmp: bmp}, ""
}

// addPictures adds pictures to the draft, operator.MaxImages at most, and
// says why one was not.
func (d *draft) addPictures(pics []picture, why string) {
	all := slices.Clone(d.pics.Peek())
	for _, p := range pics {
		if len(all) >= operator.MaxImages {
			why = locales.ComposerPicturesMax(operator.MaxImages)
			break
		}
		all = append(all, p)
	}
	d.pics.Set(all)
	d.err.Set(why)
	d.focus.Set(true)
}

// removePicture takes the i-th picture out of the draft.
func (d *draft) removePicture(i int) {
	if pics := d.pics.Peek(); i >= 0 && i < len(pics) {
		d.pics.Set(slices.Delete(slices.Clone(pics), i, i+1))
	}
}

// addFiles adds files to the draft, operator.MaxFiles at most with the
// pasted text, and says why one was not.
func (d *draft) addFiles(paths []string, why string) {
	files := slices.Clone(d.files.Peek())
	for _, p := range paths {
		if len(files)+len(d.pasted.Peek()) >= operator.MaxFiles {
			why = locales.ComposerFilesMax(operator.MaxFiles)
			break
		}
		if !slices.Contains(files, p) {
			files = append(files, p)
		}
	}
	d.files.Set(files)
	d.err.Set(why)
	d.focus.Set(true)
}

// keepLong makes words longer than a message's pasted text, which the
// conversation keeps as a file.
func (d *draft) keepLong() {
	if t := d.text.Peek(); utf8.RuneCountInString(t) > operator.MaxPastedChars {
		d.pasted.Set(append(slices.Clone(d.pasted.Peek()), t))
		d.text.Set("")
	}
}

// extra is the screen, pictures, files and pasted text the message goes
// with.
func (d *draft) extra() operator.Extra {
	x := operator.Extra{Screen: d.screen.Peek(), Files: slices.Clone(d.files.Peek()), Pasted: slices.Clone(d.pasted.Peek())}
	for _, p := range d.pics.Peek() {
		x.Images = append(x.Images, p.img)
	}
	return x
}

// words are the message, or with neither words nor quotes what it asks of
// the screen or pictures.
func (d *draft) words() string {
	text := d.text.Peek()
	switch {
	case strings.TrimSpace(text) != "" || len(d.quotes.Peek()) > 0:
		return text
	case d.screen.Peek():
		return locales.AskScreenDefault()
	case len(d.pics.Peek()) > 0:
		return locales.ComposerPicturesDefault()
	case len(d.files.Peek())+len(d.pasted.Peek()) > 0:
		return locales.ComposerFilesDefault()
	}
	return text
}

// canSend says whether the draft holds something to send: words, quotes,
// the screen, pictures or files; followed. A schedule needs words.
func (d *draft) canSend() bool {
	words := strings.TrimSpace(d.text.Get()) != ""
	if d.sched.Get() != nil {
		return words
	}
	return words || len(d.quotes.Get()) > 0 || d.screen.Get() || len(d.pics.Get()) > 0 ||
		len(d.files.Get())+len(d.pasted.Get()) > 0
}
