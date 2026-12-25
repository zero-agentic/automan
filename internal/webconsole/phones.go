package webconsole

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/gwtext"
	"github.com/zero-agentic/automan/internal/policy"
)

// phone is a phone as the wall and the drawer show it.
type phone struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	Platform driver.Platform      `json:"platform"`
	Model    string               `json:"model,omitempty"`
	Status   gateway.DeviceStatus `json:"status"`
	Line     string               `json:"line"`
	Need     string               `json:"need,omitempty"`
	// InControl is gateway.DeviceView.InControl.
	InControl bool       `json:"inControl,omitempty"`
	Task      *phoneTask `json:"task,omitempty"`
	Queued    int        `json:"queued,omitempty"`
	Groups    []string   `json:"groups"`
	Tags      []string   `json:"tags"`
	Unlock    bool       `json:"unlock,omitempty"`
	LockOpen  bool       `json:"lockOpen,omitempty"` // its lock asks for no PIN
	LastSeen  time.Time  `json:"lastSeen,omitzero"`
}

// phoneTask is the agent's task a phone runs.
type phoneTask struct {
	ID    string            `json:"id"`
	Title string            `json:"title"`
	Agent string            `json:"agent"`
	State gateway.TaskState `json:"state"`
}

// The asks a phone's tile names, the most pressing first.
const (
	needPay      = "pay"
	needApproval = "approval"
	needHandoff  = "handoff"
	needUnlock   = "unlock"
	needSetup    = "setup"
)

// need is what the phone waits for the person for, "" for nothing. An agent
// asking for the phone again after Stop holds none.
func need(id string, needs []gateway.NeedView) string {
	rank := []string{needPay, needApproval, needHandoff, needUnlock, needSetup}
	best := len(rank)
	for _, n := range needs {
		if n.DeviceID != id || n.Approval == approval.KindAfterStop {
			continue
		}
		var k string
		switch {
		case n.Kind == gateway.NeedApproval && slices.Contains(n.Classes, policy.AskPayment):
			k = needPay
		case n.Kind == gateway.NeedApproval:
			k = needApproval
		case n.Kind == gateway.NeedHandoff:
			k = needHandoff
		case n.Kind == gateway.NeedUnlock:
			k = needUnlock
		case n.Kind == gateway.NeedSetup:
			k = needSetup
		}
		if i := slices.Index(rank, k); i >= 0 && i < best {
			best = i
		}
	}
	if best == len(rank) {
		return ""
	}
	return rank[best]
}

// phones returns the phones as the wall shows them.
func (s *Server) phones() []phone {
	f := s.opt.Fleet
	needs := f.Needs()
	tasks := f.Tasks()
	out := []phone{}
	for _, d := range f.Devices() {
		out = append(out, s.phoneOf(d, tasks, needs))
	}
	return out
}

func (s *Server) canUnlock(d gateway.DeviceView) bool {
	return d.Features.Unlock && s.opt.CanUnlock != nil && s.opt.CanUnlock(d)
}

func (s *Server) phoneOf(d gateway.DeviceView, tasks []gateway.TaskView, needs []gateway.NeedView) phone {
	p := phone{
		ID: d.Info.ID, Name: d.Info.Name, Platform: d.Info.Platform, Model: d.Info.Model,
		Status: d.Status, Line: gwtext.StatusLine(d), Need: need(d.Info.ID, needs),
		Groups: nonNil(d.Groups), Tags: nonNil(d.Tags), LastSeen: d.LastSeen,
		Unlock: s.canUnlock(d), LockOpen: d.LockOpen, InControl: d.InControl,
	}
	if t := taskOf(d, tasks); t != nil {
		p.Task = &phoneTask{ID: t.ID, Title: t.Title, Agent: t.Agent, State: t.State}
	}
	if s.opt.Jobs != nil {
		p.Queued = s.opt.Jobs.Queued(d.Info.ID)
	}
	return p
}

// taskOf is the task the phone runs, nil for none.
func taskOf(d gateway.DeviceView, tasks []gateway.TaskView) *gateway.TaskView {
	if d.TaskID == "" {
		return nil
	}
	for i := range tasks {
		if tasks[i].ID == d.TaskID {
			return &tasks[i]
		}
	}
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// group is a group of phones.
type group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

func (s *Server) servePhones(w http.ResponseWriter, r *http.Request) {
	groups := []group{}
	for _, g := range s.opt.Fleet.Groups() {
		groups = append(groups, group{ID: g.ID, Name: g.Name, Members: nonNil(g.Members)})
	}
	writeJSON(w, struct {
		Phones []phone `json:"phones"`
		Groups []group `json:"groups"`
	}{s.phones(), groups})
}

// phoneDetail is a phone as its drawer shows it.
type phoneDetail struct {
	phone
	Battery *driver.Battery `json:"battery,omitempty"`
	Storage *driver.Storage `json:"storage,omitempty"`
	Steps   []step          `json:"steps"`
}

// step is one step of the phone's task.
type step struct {
	Text   string    `json:"text"`
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

// maxSteps is how many of the task's last steps the drawer shows.
const maxSteps = 30

func (s *Server) servePhone(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "no_phone")
		return
	}
	tasks := s.opt.Fleet.Tasks()
	out := phoneDetail{phone: s.phoneOf(d, tasks, s.opt.Fleet.Needs()), Steps: []step{}}
	if v, err := s.opt.Fleet.PhoneVitals(r.Context(), d.Info.ID); err == nil {
		out.Battery, out.Storage = v.Battery, v.Storage
	}
	if t := taskOf(d, tasks); t != nil {
		steps := t.Steps[max(0, len(t.Steps)-maxSteps):]
		for i := len(steps) - 1; i >= 0; i-- {
			out.Steps = append(out.Steps, step{Text: gwtext.Step(steps[i].Text), Status: steps[i].Status, At: steps[i].At})
		}
	}
	writeJSON(w, out)
}

// device returns the phone with the id.
func (s *Server) device(id string) (gateway.DeviceView, bool) {
	for _, d := range s.opt.Fleet.Devices() {
		if d.Info.ID == id {
			return d, true
		}
	}
	return gateway.DeviceView{}, false
}

// phoneAction serves a POST that acts on one phone.
func (s *Server) phoneAction(act func(id string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, ok := s.device(id); !ok {
			writeError(w, http.StatusNotFound, "no_phone")
			return
		}
		answer(w, act(id))
	}
}

func (s *Server) setTags(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tags []string `json:"tags"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	answer(w, s.opt.Fleet.SetTags(r.Context(), r.PathValue("id"), body.Tags))
}

func (s *Server) setMembers(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	var err error
	if len(body.Add) > 0 {
		err = s.opt.Fleet.AddMembers(r.Context(), id, body.Add)
	}
	if err == nil && len(body.Remove) > 0 {
		err = s.opt.Fleet.RemoveMembers(r.Context(), id, body.Remove)
	}
	answer(w, err)
}

func (s *Server) stopAll(w http.ResponseWriter, r *http.Request) {
	if s.opt.Jobs != nil {
		s.opt.Jobs.StopAll()
	}
	answer(w, s.opt.Fleet.StopAll())
}

// readJSON reads the request's body into v, or answers 400.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "body")
		return false
	}
	return true
}

// answer answers a change: done, or what went wrong in the gateway's
// words.
func answer(w http.ResponseWriter, err error) {
	if err == nil {
		writeJSON(w, struct{}{})
		return
	}
	code := http.StatusConflict
	if errors.Is(err, gateway.ErrUnknownGroup) {
		code = http.StatusNotFound
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(struct {
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}{"failed", err.Error()})
}
