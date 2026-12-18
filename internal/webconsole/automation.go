package webconsole

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/gwtext"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/schedule"
)

// --- flows ---

type flowSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Steps int    `json:"steps"`
}

func (s *Server) serveFlows(w http.ResponseWriter, r *http.Request) {
	out := []flowSummary{}
	if s.opt.Flows != nil {
		list, _ := s.opt.Flows.List()
		for _, f := range list {
			out = append(out, flowSummary{ID: f.ID, Name: f.Name, Steps: len(f.Steps)})
		}
	}
	writeJSON(w, struct {
		Flows []flowSummary `json:"flows"`
	}{out})
}

// flowStep is a step of a flow's outline.
type flowStep struct {
	ID      string    `json:"id"`
	Kind    spec.Kind `json:"kind"`
	Title   string    `json:"title"`
	Dataset string    `json:"dataset,omitempty"`
}

func (s *Server) flow(w http.ResponseWriter, r *http.Request) (spec.Flow, bool) {
	if s.opt.Flows == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return spec.Flow{}, false
	}
	f, err := s.opt.Flows.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_flow")
		return spec.Flow{}, false
	}
	return f, true
}

func (s *Server) serveFlow(w http.ResponseWriter, r *http.Request) {
	f, ok := s.flow(w, r)
	if !ok {
		return
	}
	steps := []flowStep{}
	for _, st := range f.Steps {
		title := st.Title
		switch {
		case title != "":
		case st.Agent != nil:
			title = st.Agent.Goal
		case st.Handoff != nil:
			title = st.Handoff.Message
		case st.Action != nil:
			title = st.Action.Tool
		default:
			title = st.ID
		}
		steps = append(steps, flowStep{ID: st.ID, Kind: st.Kind, Title: title, Dataset: st.Dataset})
	}
	writeJSON(w, struct {
		ID    string     `json:"id"`
		Name  string     `json:"name"`
		Steps []flowStep `json:"steps"`
		Vars  []string   `json:"vars"`
	}{f.ID, f.Name, steps, nonNil(f.Vars(s.stepColumns(f)))})
}

// stepColumns are, by step, the columns of the dataset the step binds.
func (s *Server) stepColumns(f spec.Flow) map[string][]string {
	out := map[string][]string{}
	if s.opt.Datasets == nil {
		return out
	}
	for _, st := range f.Steps {
		if id := strings.TrimSpace(st.Dataset); id != "" {
			if t, err := s.opt.Datasets.Get(id); err == nil {
				out[st.ID] = columnNames(t.Columns)
			}
		}
	}
	return out
}

// runFlow runs a flow on phones, as its run panel does.
func (s *Server) runFlow(w http.ResponseWriter, r *http.Request) {
	f, ok := s.flow(w, r)
	if !ok {
		return
	}
	var body struct {
		Target  operator.Target             `json:"target"`
		Dataset string                      `json:"dataset"`
		Vars    map[string]operator.FlowVar `json:"vars"`
		Trial   bool                        `json:"trial"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	cfg, ok := s.opt.Config()
	if !ok {
		answer(w, errNoModel)
		return
	}
	spec := operator.FlowSpec(operator.FlowRun{Flow: f, Target: body.Target, Dataset: body.Dataset, Vars: body.Vars, Trial: body.Trial})
	id, err := s.opt.Jobs.StartJob(cfg, spec)
	if err != nil {
		answer(w, err)
		return
	}
	writeJSON(w, struct {
		ID string `json:"id"`
	}{id})
}

// --- schedules ---

type scheduleView struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Flow   string          `json:"flow,omitempty"`
	Device string          `json:"device,omitempty"`
	Target schedule.Target `json:"target"`
	Paused bool            `json:"paused,omitempty"`
	Repeat string          `json:"repeat"`
	Times  []string        `json:"times,omitempty"`
	Next   time.Time       `json:"next,omitzero"`
	Last   *schedule.Run   `json:"last,omitempty"`
}

func (s *Server) scheduleView(sc schedule.Schedule, now time.Time) scheduleView {
	v := scheduleView{ID: sc.ID, Flow: sc.Flow, Device: sc.Device, Target: sc.Target, Paused: sc.Paused, Repeat: sc.Repeat, Times: sc.Times}
	v.Name, _, _ = strings.Cut(strings.TrimSpace(sc.Task), "\n")
	if sc.Flow != "" && s.opt.Flows != nil {
		if f, err := s.opt.Flows.Get(sc.Flow); err == nil {
			v.Name = cmp.Or(v.Name, f.Name)
		}
	}
	if !sc.Paused {
		if t, ok := sc.Next(now, s.opt.Schedules.Local()); ok {
			v.Next = t
		}
	}
	if n := len(sc.Runs); n > 0 {
		last := sc.Runs[n-1]
		v.Last = &last
	}
	return v
}

func (s *Server) serveSchedules(w http.ResponseWriter, r *http.Request) {
	out := []scheduleView{}
	if s.opt.Schedules != nil {
		now := time.Now()
		for _, sc := range s.opt.Schedules.List() {
			out = append(out, s.scheduleView(sc, now))
		}
	}
	writeJSON(w, struct {
		Schedules []scheduleView `json:"schedules"`
	}{out})
}

var errNoSchedules = errors.New("schedules run only while Automan's window is open")

// editSchedule changes what the page edits of a schedule: who it goes to.
func (s *Server) editSchedule(w http.ResponseWriter, r *http.Request) {
	if s.opt.Schedules == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return
	}
	var body struct {
		Target schedule.Target `json:"target"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	sc, ok := s.opt.Schedules.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "no_schedule")
		return
	}
	if sc.Device != "" {
		writeError(w, http.StatusBadRequest, "target")
		return
	}
	sc.Target = body.Target
	_, err := s.opt.Schedules.Save(sc, time.Now())
	answer(w, err)
}

func (s *Server) pauseSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}
	if s.opt.Schedules == nil || !readJSON(w, r, &body) {
		if s.opt.Schedules == nil {
			writeError(w, http.StatusNotFound, "no_runner")
		}
		return
	}
	answer(w, s.opt.Schedules.SetPaused(r.PathValue("id"), body.Paused, time.Now()))
}

func (s *Server) runSchedule(w http.ResponseWriter, r *http.Request) {
	if s.opt.RunSchedule == nil {
		answer(w, errNoSchedules)
		return
	}
	answer(w, s.opt.RunSchedule(r.PathValue("id")))
}

// --- datasets ---

const maxDatasetRows = 500

func (s *Server) serveDataset(w http.ResponseWriter, r *http.Request) {
	if s.opt.Datasets == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return
	}
	t, err := s.opt.Datasets.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_dataset")
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	offset = max(0, min(offset, len(t.Cells)))
	end := min(len(t.Cells), offset+maxDatasetRows)
	writeJSON(w, struct {
		datasetInfo
		Offset int        `json:"offset"`
		Cells  [][]string `json:"cells"`
	}{datasetInfo{ID: t.ID, Name: t.Name, Rows: len(t.Cells), Columns: columnNames(t.Columns), Updated: t.Updated}, offset, t.Cells[offset:end]})
}

func (s *Server) serveDatasetCSV(w http.ResponseWriter, r *http.Request) {
	if s.opt.Datasets == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return
	}
	t, err := s.opt.Datasets.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_dataset")
		return
	}
	writeCSV(w, t.Name, t.CSV())
}

func writeCSV(w http.ResponseWriter, name string, b []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+csvName(name)+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// --- activity ---

type activityTask struct {
	ID      string            `json:"id"`
	Phone   string            `json:"phone"`
	Agent   string            `json:"agent"`
	Title   string            `json:"title"`
	State   gateway.TaskState `json:"state"`
	Outcome string            `json:"outcome,omitempty"`
	Started time.Time         `json:"started"`
	Ended   time.Time         `json:"ended,omitzero"`
	Steps   []step            `json:"steps,omitempty"`
}

func activityOf(t gateway.TaskView) activityTask {
	return activityTask{ID: t.ID, Phone: t.DeviceName, Agent: t.Agent, Title: t.Title, State: t.State, Outcome: t.Outcome, Started: t.Started, Ended: t.Ended}
}

const activityPage = 50

func (s *Server) history(r *http.Request) ([]gateway.TaskView, error) {
	q := gateway.HistoryQuery{Search: strings.TrimSpace(r.URL.Query().Get("q")), Limit: activityPage}
	if b := r.URL.Query().Get("before"); b != "" {
		if t, err := time.Parse(time.RFC3339Nano, b); err == nil {
			q.Before = t
		}
	}
	return s.opt.Fleet.History(r.Context(), q)
}

func (s *Server) serveActivity(w http.ResponseWriter, r *http.Request) {
	list, err := s.history(r)
	if err != nil {
		answer(w, err)
		return
	}
	out := []activityTask{}
	for _, t := range list {
		out = append(out, activityOf(t))
	}
	writeJSON(w, struct {
		Tasks []activityTask `json:"tasks"`
	}{out})
}

func (s *Server) serveActivityTask(w http.ResponseWriter, r *http.Request) {
	t, ok, err := s.opt.Fleet.Task(r.Context(), r.PathValue("id"))
	if err != nil || !ok {
		writeError(w, http.StatusNotFound, "no_task")
		return
	}
	out := activityOf(t)
	for _, st := range t.Steps {
		out.Steps = append(out.Steps, step{Text: gwtext.Step(st.Text), Status: st.Status, At: st.At})
	}
	writeJSON(w, out)
}

func (s *Server) serveActivityCSV(w http.ResponseWriter, r *http.Request) {
	list, err := s.history(r)
	if err != nil {
		answer(w, err)
		return
	}
	var b bytes.Buffer
	cw := csv.NewWriter(&b)
	cw.Write([]string{"started", "ended", "phone", "agent", "task", "outcome"})
	for _, t := range list {
		ended := ""
		if !t.Ended.IsZero() {
			ended = t.Ended.Format(time.RFC3339)
		}
		cw.Write([]string{t.Started.Format(time.RFC3339), ended, t.DeviceName, t.Agent, t.Title, cmp.Or(t.Outcome, string(t.State))})
	}
	cw.Flush()
	writeCSV(w, "activity", b.Bytes())
}

func (s *Server) automationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/flows", s.serveFlows)
	mux.HandleFunc("GET /api/flows/{id}", s.serveFlow)
	mux.HandleFunc("POST /api/flows/{id}/run", s.runFlow)
	mux.HandleFunc("GET /api/schedules", s.serveSchedules)
	mux.HandleFunc("PUT /api/schedules/{id}", s.editSchedule)
	mux.HandleFunc("POST /api/schedules/{id}/pause", s.pauseSchedule)
	mux.HandleFunc("POST /api/schedules/{id}/run", s.runSchedule)
	mux.HandleFunc("GET /api/datasets/{id}", s.serveDataset)
	mux.HandleFunc("GET /api/datasets/{id}/csv", s.serveDatasetCSV)
	mux.HandleFunc("GET /api/activity", s.serveActivity)
	mux.HandleFunc("GET /api/activity/csv", s.serveActivityCSV)
	mux.HandleFunc("GET /api/activity/{id}", s.serveActivityTask)
}
