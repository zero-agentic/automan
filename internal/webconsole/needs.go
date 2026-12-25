package webconsole

import (
	"bytes"
	"cmp"
	"errors"
	"image/jpeg"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/gwtext"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// The sections of Needs you.
const (
	secApprove  = "approve"  // approvals
	secAct      = "act"      // the person acts on a phone: a handoff, unlocking, a setup step
	secRows     = "rows"     // a task's rows that wait: held for an answer, or to check
	secComputer = "computer" // only Automan on the computer answers
)

// item is one card of Needs you: a request, requests that one answer
// takes (gateway.GroupNeeds), or a task's row.
type item struct {
	Key      string    `json:"key"`
	Section  string    `json:"section"`
	Kind     string    `json:"kind"` // gateway.NeedKind, "confirm", "held" or "review"
	Title    string    `json:"title"`
	Detail   string    `json:"detail,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Job      *jobRef   `json:"job,omitempty"`
	Deadline time.Time `json:"deadline,omitzero"`
	// PerPhone: each phone is answered on its own, never all at once.
	PerPhone  bool `json:"perPhone,omitempty"`
	AllowTask bool `json:"allowTask,omitempty"`
	Pay       bool `json:"pay,omitempty"`
	// EndsOnUnlock: unlocking the phone answers the handoff.
	EndsOnUnlock bool       `json:"endsOnUnlock,omitempty"`
	Diff         string     `json:"diff,omitempty"`
	Phones       []needItem `json:"phones"`
	// Row, Fields and Typed are a task's row's: its number, the values the
	// model was unsure of, and whether one must be typed.
	Row    int      `json:"row,omitempty"`
	Fields []string `json:"fields,omitempty"`
	Typed  bool     `json:"typed,omitempty"`
}

// needItem is one phone's request in an item.
type needItem struct {
	Need   string `json:"need,omitempty"`
	Device string `json:"device"`
	Name   string `json:"name"`
	Row    string `json:"row,omitempty"`
	Locked bool   `json:"locked,omitempty"`
	Unlock bool   `json:"unlock,omitempty"`
	// Shot is the screenshot's size, zero without one; Target and Point
	// are where the action goes on it.
	Shot *shot `json:"shot,omitempty"`
}

type shot struct {
	W      int          `json:"w"`
	H      int          `json:"h"`
	Target screen.Rect  `json:"target"`
	Point  screen.Point `json:"point"`
	To     screen.Point `json:"to"`
}

type jobRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// computerOnly reports whether only Automan on the computer answers a
// request: an agent's first connection, and opening an app a rule blocks.
func computerOnly(n gateway.NeedView) bool {
	return gwtext.NewAgentNeed(n) || n.Unblock
}

// items are Needs you's cards, each task's first, in the order the
// gateway keeps.
func (s *Server) items() []item {
	needs := s.opt.Fleet.Needs()
	devices := s.opt.Fleet.Devices()
	var jobs []operator.Job
	if s.opt.Jobs != nil {
		jobs = s.opt.Jobs.Jobs()
	}
	jobOf := func(id string) *operator.Job {
		for i := range jobs {
			if jobs[i].ID == id {
				return &jobs[i]
			}
		}
		return nil
	}
	out := []item{}
	byJob := map[string][]gateway.NeedView{}
	var outside []gateway.NeedView
	for _, n := range needs {
		if n.Job != "" && jobOf(n.Job) != nil {
			byJob[n.Job] = append(byJob[n.Job], n)
		} else {
			outside = append(outside, n)
		}
	}
	for _, j := range jobs {
		ref := &jobRef{ID: j.ID, Title: j.Spec.Heading()}
		latest := j.Latest()
		if ns := byJob[j.ID]; len(ns) > 0 {
			for _, g := range gateway.GroupNeeds(ns, s.jobMode(j.ID)) {
				it := s.itemOf(g, devices, latest)
				it.Job = ref
				out = append(out, it)
			}
		}
		for i, sub := range latest {
			row := i + 1
			switch sub.State {
			case operator.SubHeld:
				h := operator.Held{}
				if sub.Held != nil {
					h = *sub.Held
				}
				out = append(out, item{
					Key: "held:" + j.ID + ":" + strconv.Itoa(row), Section: secRows, Kind: "held", Job: ref, Row: row,
					Title: cmp.Or(h.Title, gwtext.RuleName(h.Rule)), Detail: h.App, Deadline: h.Until,
					Phones: []needItem{{Device: sub.Device, Name: sub.DeviceName, Row: rowName(row, sub)}},
				})
			case operator.SubReview:
				var names []string
				typed := false
				for _, f := range j.Spec.Outputs {
					if v, ok := sub.Values[f.Name]; ok && v.Unsure {
						names = append(names, f.Name)
						typed = typed || f.Type == operator.FieldNumber && v.Number == nil || f.Type == operator.FieldBool && v.Bool == nil
					}
				}
				out = append(out, item{
					Key: "review:" + j.ID + ":" + strconv.Itoa(row), Section: secRows, Kind: "review", Job: ref, Row: row,
					Title: rowName(row, sub), Fields: names, Typed: typed,
					Phones: []needItem{{Device: sub.Device, Name: sub.DeviceName}},
				})
			}
		}
	}
	for _, n := range outside {
		out = append(out, s.itemOf(gateway.NeedGroup{Key: n.ID, Needs: []gateway.NeedView{n}, Deadline: n.Deadline}, devices, nil))
	}
	return out
}

// rowName is a row's number and name.
func rowName(row int, sub operator.SubTask) string {
	if sub.Name == "" {
		return strconv.Itoa(row)
	}
	return strconv.Itoa(row) + " · " + sub.Name
}

func (s *Server) jobMode(job string) policy.Mode {
	if m, ok := s.opt.Jobs.JobMode(job); ok && m != "" {
		return m
	}
	m, _ := s.opt.Mode()
	return m
}

func (s *Server) itemOf(g gateway.NeedGroup, devices []gateway.DeviceView, latest []operator.SubTask) item {
	first := g.Needs[0]
	it := item{
		Key: g.Key, Kind: string(first.Kind), Title: gwtext.NeedTitle(first), Detail: gwtext.NeedDetail(first),
		Agent: first.Agent, Deadline: g.Deadline, PerPhone: g.PerPhone, EndsOnUnlock: first.EndsOnUnlock,
		AllowTask: true, Phones: []needItem{},
	}
	switch {
	case computerOnly(first):
		it.Section = secComputer
	case first.Kind == gateway.NeedApproval:
		it.Section = secApprove
		if first.Approval == approval.KindConfirm {
			it.Kind, it.Diff = "confirm", first.Diff
		}
	default:
		it.Section = secAct
	}
	for _, n := range g.Needs {
		it.AllowTask = it.AllowTask && n.AllowTask
		it.Pay = it.Pay || slices.Contains(n.Classes, policy.AskPayment)
		p := needItem{Need: n.ID, Device: n.DeviceID, Name: n.DeviceName}
		if n.Row >= 1 && n.Row <= len(latest) {
			p.Row = rowName(n.Row, latest[n.Row-1])
		}
		if i := slices.IndexFunc(devices, func(d gateway.DeviceView) bool { return d.Info.ID == n.DeviceID }); i >= 0 {
			d := devices[i]
			p.Locked = d.Status == gateway.DeviceLocked
			p.Unlock = p.Locked && d.Features.Unlock && !d.UnlockRefused && s.opt.CanUnlock != nil && s.opt.CanUnlock(d.Info.ID)
		}
		if n.Screenshot != nil {
			b := n.Screenshot.Bounds()
			p.Shot = &shot{W: b.Dx(), H: b.Dy(), Target: n.Target, Point: n.Point, To: n.To}
		}
		it.Phones = append(it.Phones, p)
	}
	return it
}

func (s *Server) serveNeeds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, struct {
		Items []item `json:"items"`
	}{s.items()})
}

func (s *Server) need(id string) (gateway.NeedView, bool) {
	for _, n := range s.opt.Fleet.Needs() {
		if n.ID == id {
			return n, true
		}
	}
	return gateway.NeedView{}, false
}

func (s *Server) serveShot(w http.ResponseWriter, r *http.Request) {
	n, ok := s.need(r.PathValue("id"))
	if !ok || n.Screenshot == nil {
		writeError(w, http.StatusNotFound, "no_shot")
		return
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, n.Screenshot, &jpeg.Options{Quality: 80}); err != nil {
		writeError(w, http.StatusInternalServerError, "shot")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Write(b.Bytes())
}

// The answers a page may give.
var pageDecisions = []gateway.Decision{gateway.AllowOnce, gateway.AllowTask, gateway.Deny, gateway.TakeOver}

var errComputerOnly = errors.New("only Automan on the computer answers this")

// decide answers requests, each the same: those of a card, or the phones
// of it the person picked.
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Needs    []string         `json:"needs"`
		Decision gateway.Decision `json:"decision"`
		Note     string           `json:"note"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !slices.Contains(pageDecisions, body.Decision) || len(body.Needs) == 0 {
		writeError(w, http.StatusBadRequest, "decision")
		return
	}
	for _, id := range body.Needs {
		n, ok := s.need(id)
		if !ok {
			continue // answered meanwhile, here or on the computer
		}
		if computerOnly(n) {
			answer(w, errComputerOnly)
			return
		}
		if err := s.opt.Fleet.Decide(id, body.Decision, body.Note); err != nil && !errors.Is(err, gateway.ErrUnknownNeed) {
			answer(w, err)
			return
		}
	}
	answer(w, nil)
}

func (s *Server) answerHeld(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Allow bool `json:"allow"`
	}
	row, ok := s.jobRow(w, r)
	if !ok || !readJSON(w, r, &body) {
		return
	}
	answer(w, s.opt.Jobs.AnswerHeld(r.PathValue("id"), row, body.Allow))
}

func (s *Server) acceptRow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]operator.Value `json:"values"`
	}
	row, ok := s.jobRow(w, r)
	if !ok || !readJSON(w, r, &body) {
		return
	}
	answer(w, s.opt.Jobs.AcceptRow(r.PathValue("id"), row, body.Values))
}

// jobRow is the row the path names, of a runner's task.
func (s *Server) jobRow(w http.ResponseWriter, r *http.Request) (int, bool) {
	if s.opt.Jobs == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return 0, false
	}
	row, err := strconv.Atoi(r.PathValue("row"))
	if err != nil || row < 1 {
		writeError(w, http.StatusBadRequest, "row")
		return 0, false
	}
	return row, true
}
