package webconsole

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
)

// jobSummary is a task as the tasks page lists it.
type jobSummary struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	State      operator.JobState `json:"state"`
	Trial      bool              `json:"trial,omitempty"`
	Continued  bool              `json:"continued,omitempty"`
	NeedsGrant bool              `json:"needsGrant,omitempty"`
	Flow       bool              `json:"flow,omitempty"`
	Created    time.Time         `json:"created"`
	Started    time.Time         `json:"started,omitzero"`
	Ended      time.Time         `json:"ended,omitzero"`
	Phones     int               `json:"phones"`
	// The rows, by where their latest attempt stands.
	Rows    int `json:"rows"`
	Done    int `json:"done"`
	Failed  int `json:"failed"`
	Running int `json:"running"`
	Asks    int `json:"asks"`
}

func summaryOf(j operator.Job) jobSummary {
	out := jobSummary{
		ID: j.ID, Title: j.Spec.Heading(), State: j.State, Trial: j.Spec.Trial, Continued: j.Continued, NeedsGrant: j.NeedsGrant,
		Flow: j.Spec.FlowID != "" || j.Spec.Flow != nil, Created: j.Created, Started: j.Started, Ended: j.Ended,
		Phones: len(j.Spec.Target.Phones),
	}
	latest := j.Latest()
	out.Rows = len(latest)
	for _, s := range latest {
		switch s.State {
		case operator.SubDone, operator.SubUnattended:
			out.Done++
		case operator.SubFailed, operator.SubStopped, operator.SubSkipped, operator.SubInterrupted:
			out.Failed++
		case operator.SubRunning:
			out.Running++
		case operator.SubHeld, operator.SubReview:
			out.Asks++
		}
	}
	return out
}

func (s *Server) serveJobs(w http.ResponseWriter, r *http.Request) {
	out := []jobSummary{}
	if s.opt.Jobs != nil {
		for _, j := range s.opt.Jobs.Jobs() {
			out = append(out, summaryOf(j))
		}
	}
	slices.SortStableFunc(out, func(a, b jobSummary) int { return b.Created.Compare(a.Created) })
	writeJSON(w, struct {
		Jobs []jobSummary `json:"jobs"`
	}{out})
}

// jobDetail is a task as its page shows it.
type jobDetail struct {
	jobSummary
	Text        string                 `json:"text,omitempty"`
	Dist        operator.Dist          `json:"dist"`
	Concurrency int                    `json:"concurrency"`
	Retry       int                    `json:"retry"`
	Outputs     []operator.OutputField `json:"outputs"`
	Members     []jobPhone             `json:"members"`
	List        []jobRow               `json:"list"`
	// Dataset is the dataset the rows came from, which results may be
	// written back to; Undo reports whether the last write can be undone.
	Dataset string `json:"dataset,omitempty"`
	Undo    bool   `json:"undo,omitempty"`
	// Compose is the send task form of a proposed task, for Edit; nil
	// when the form cannot hold it.
	Compose *operator.Compose `json:"compose,omitempty"`
}

type jobPhone struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Out         bool   `json:"out,omitempty"`
	Quarantined string `json:"quarantined,omitempty"`
}

type jobRow struct {
	Row        int               `json:"row"`
	Name       string            `json:"name,omitempty"`
	State      operator.SubState `json:"state,omitempty"`
	Attempt    int               `json:"attempt,omitempty"`
	Device     string            `json:"device,omitempty"`
	DeviceName string            `json:"deviceName,omitempty"`
	Summary    string            `json:"summary,omitempty"`
	Cause      string            `json:"cause,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
	Unsure     []string          `json:"unsure,omitempty"`
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) (operator.Job, bool) {
	if s.opt.Jobs == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return operator.Job{}, false
	}
	j, ok := s.opt.Jobs.Job(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "no_job")
		return operator.Job{}, false
	}
	return j, true
}

func (s *Server) serveJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	out := jobDetail{jobSummary: summaryOf(j), Text: j.Spec.Current().Text, Dist: j.Spec.Dist, Concurrency: j.Spec.Concurrency,
		Retry: j.Spec.Retry, Outputs: nonNilFields(j.Spec.Outputs), Members: []jobPhone{}, List: []jobRow{}}
	names := map[string]string{}
	for _, d := range s.opt.Fleet.Devices() {
		names[d.Info.ID] = d.Info.Name
	}
	for _, id := range j.Spec.Target.Phones {
		out.Members = append(out.Members, jobPhone{ID: id, Name: names[id], Out: slices.Contains(j.Out, id), Quarantined: j.QuarantineReason(id)})
	}
	for i, sub := range j.Latest() {
		row := jobRow{Row: i + 1, Name: sub.Name, State: sub.State, Attempt: sub.Attempt, Device: sub.Device, DeviceName: sub.DeviceName,
			Summary: sub.Summary, Cause: sub.Cause}
		for name, v := range sub.Values {
			if row.Values == nil {
				row.Values = map[string]string{}
			}
			row.Values[name] = v.Cell()
			if v.Unsure {
				row.Unsure = append(row.Unsure, name)
			}
		}
		out.List = append(out.List, row)
	}
	if c, ok := operator.ComposeOf(j.Spec); ok && j.State == operator.JobProposed {
		out.Compose = &c
	}
	if j.Spec.Source.Kind == operator.SourceDataset {
		out.Dataset = j.Spec.Source.Dataset
		out.Undo = s.opt.Datasets != nil && s.opt.Datasets.CanUndo(out.Dataset)
	}
	writeJSON(w, out)
}

func nonNilFields(f []operator.OutputField) []operator.OutputField {
	if f == nil {
		return []operator.OutputField{}
	}
	return f
}

func (s *Server) serveJobCSV(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+csvName(j.Spec.Heading())+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(j.CSV())
}

// csvName is a file name from a title: no quotes, slashes or control
// characters.
func csvName(title string) string {
	out := []rune{}
	for _, c := range title {
		if c < 0x20 || c == '"' || c == '/' || c == '\\' || c == 0x7f {
			c = '_'
		}
		out = append(out, c)
		if len(out) >= 80 {
			break
		}
	}
	if len(out) == 0 {
		return "task"
	}
	return string(out)
}

var errNoModel = errors.New("choose a model for Automan's tasks in Settings on the computer")

// startJob sends a task to phones from the send task form.
func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	if s.opt.Jobs == nil {
		writeError(w, http.StatusNotFound, "no_runner")
		return
	}
	var c operator.Compose
	if !readJSON(w, r, &c) {
		return
	}
	spec, err := operator.ComposeSpec(c)
	if err != nil {
		answer(w, err)
		return
	}
	cfg, ok := s.opt.Config()
	if !ok {
		answer(w, errNoModel)
		return
	}
	id, err := s.opt.Jobs.StartJob(cfg, spec)
	if err != nil {
		answer(w, err)
		return
	}
	writeJSON(w, struct {
		ID string `json:"id"`
	}{id})
}

// jobAction serves a POST on a task. A start that needs the person's
// authorization waits for their answer, in Needs you here or on the
// computer, before it answers.
func (s *Server) jobAction(act func(r *http.Request, id string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.job(w, r); !ok {
			return
		}
		answer(w, act(r, r.PathValue("id")))
	}
}

func (s *Server) jobRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/jobs", s.serveJobs)
	mux.HandleFunc("POST /api/jobs", s.startJob)
	mux.HandleFunc("GET /api/jobs/{id}", s.serveJob)
	mux.HandleFunc("GET /api/jobs/{id}/csv", s.serveJobCSV)
	simple := map[string]func(id string) error{
		"confirm":  func(id string) error { return s.opt.Jobs.ConfirmJob(id) },
		"discard":  func(id string) error { s.opt.Jobs.StopJob(id); return nil },
		"stop":     func(id string) error { s.opt.Jobs.StopJob(id); return nil },
		"pause":    func(id string) error { return s.opt.Jobs.PauseJob(id) },
		"resume":   func(id string) error { return s.opt.Jobs.ResumeJob(id) },
		"continue": func(id string) error { return s.opt.Jobs.ContinueJob(id) },
	}
	for name, fn := range simple {
		mux.HandleFunc("POST /api/jobs/{id}/"+name, s.jobAction(func(_ *http.Request, id string) error { return fn(id) }))
	}
	mux.HandleFunc("POST /api/jobs/{id}/retry", s.jobAction(func(r *http.Request, id string) error {
		var body struct {
			Rows []int `json:"rows"`
		}
		if err := decodeBody(r, &body); err != nil {
			return err
		}
		return s.opt.Jobs.RetryRows(id, body.Rows)
	}))
	mux.HandleFunc("POST /api/jobs/{id}/concurrency", s.jobAction(func(r *http.Request, id string) error {
		var body struct {
			N int `json:"n"`
		}
		if err := decodeBody(r, &body); err != nil {
			return err
		}
		return s.opt.Jobs.SetConcurrency(id, body.N)
	}))
	mux.HandleFunc("POST /api/jobs/{id}/phones", s.jobAction(func(r *http.Request, id string) error {
		var body struct {
			Add    []string `json:"add"`
			Remove []string `json:"remove"`
		}
		if err := decodeBody(r, &body); err != nil {
			return err
		}
		if len(body.Add) > 0 {
			if err := s.opt.Jobs.AddPhones(id, body.Add); err != nil {
				return err
			}
		}
		for _, d := range body.Remove {
			if err := s.opt.Jobs.RemovePhone(id, d); err != nil {
				return err
			}
		}
		return nil
	}))
	mux.HandleFunc("POST /api/jobs/{id}/writeback", s.jobAction(func(r *http.Request, id string) error {
		var body struct {
			Fields  []string `json:"fields"`
			Replace bool     `json:"replace"`
		}
		if err := decodeBody(r, &body); err != nil {
			return err
		}
		_, err := s.opt.Jobs.WriteBack(id, body.Fields, body.Replace)
		return err
	}))
	mux.HandleFunc("POST /api/jobs/{id}/undo-writeback", s.jobAction(func(r *http.Request, id string) error {
		j, _ := s.opt.Jobs.Job(id)
		return s.opt.Jobs.UndoWriteBack(j.Spec.Source.Dataset)
	}))
}

var errBody = errors.New("the request's body is not what this takes")

func decodeBody(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return errBody
	}
	return nil
}

// datasetsList is the datasets, for the send task form.
func (s *Server) serveDatasets(w http.ResponseWriter, r *http.Request) {
	out := []datasetInfo{}
	if s.opt.Datasets != nil {
		list, _ := s.opt.Datasets.List()
		for _, d := range list {
			out = append(out, datasetInfo{ID: d.ID, Name: d.Name, Rows: d.Rows, Columns: columnNames(d.Columns), Updated: d.Updated})
		}
	}
	writeJSON(w, struct {
		Datasets []datasetInfo `json:"datasets"`
	}{out})
}

type datasetInfo struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Rows    int       `json:"rows"`
	Columns []string  `json:"columns"`
	Updated time.Time `json:"updated"`
}

func columnNames(cols []dataset.Column) []string {
	out := []string{}
	for _, c := range cols {
		out = append(out, c.Name)
	}
	return out
}
