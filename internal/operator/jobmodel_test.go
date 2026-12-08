package operator

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/api/apitest"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
)

// jobModel is a model that answers from what a request holds, so that rows
// on several phones can be served at once: it reads the query out of the
// row's words, opens Dinely, types the query into its search field, and
// finishes. A query listed in fails fails that many attempts first, one in
// errs meets that many errors of the model service.
type jobModel struct {
	mu       sync.Mutex
	fails    map[string]int
	errs     map[string]int
	firsts   []string // the first message of each row, as it came
	tools    []string // the tools of the first request
	requests int
	// hold, when set, makes a row's second request wait for it to close.
	hold chan struct{}
}

var (
	queryRe   = regexp.MustCompile(`Search for ([^\n]+)`)
	attemptRe = regexp.MustCompile(`This is attempt (\d+)`)
	searchRe  = regexp.MustCompile(`\[(\d+)\] \w+ "Search dishes`)
)

func (m *jobModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := readJobRequest(r)
	body, first, assistant := q.body, q.first, q.assistant
	query := ""
	if q := queryRe.FindStringSubmatch(first); q != nil {
		query = strings.TrimSpace(q[1])
	}
	attempt := 1
	if a := attemptRe.FindStringSubmatch(first); a != nil {
		attempt, _ = strconv.Atoi(a[1])
	}
	m.mu.Lock()
	m.requests++
	if assistant == 0 {
		m.firsts = append(m.firsts, first)
		if m.tools == nil {
			m.tools = q.toolNames()
		}
	}
	fail, broken := attempt <= m.fails[query], attempt <= m.errs[query]
	hold := m.hold
	m.mu.Unlock()
	var out map[string]any
	switch {
	case assistant == 0 && broken:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"overloaded"}}`))
		return
	case assistant == 0 && fail:
		out = message("tool_use", 100, use("c0", finishName, map[string]any{"outcome": "failed", "summary": "Could not search " + query}))
	case assistant == 0:
		out = message("tool_use", 100, use("c0", "phone_launch", map[string]any{"app": "Dinely"}))
	case assistant == 1:
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		ref := 0
		if s := searchRe.FindStringSubmatch(lastText(body)); s != nil {
			ref, _ = strconv.Atoi(s[1])
		}
		out = message("tool_use", 100, use("c1", "phone_type", map[string]any{"ref": ref, "text": query}))
	default:
		out = message("tool_use", 100, use("c2", finishName, map[string]any{"outcome": "done", "summary": "Searched " + query}))
	}
	apitest.JSON(w, r, out)
}

// setHold makes the second request of every row wait for ch to close; nil
// lets them go on.
func (m *jobModel) setHold(ch chan struct{}) {
	m.mu.Lock()
	m.hold = ch
	m.mu.Unlock()
}

// textOf is the text of a message's content.
func textOf(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, b := range c {
			if b, _ := b.(map[string]any); b["type"] == "text" {
				s, _ := b["text"].(string)
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// rigGateway, when a test sets it (and restores it), changes the gateway's
// options before a rig starts it.
var rigGateway func(*gateway.Options)

// jobRig is n demo phones, a gateway and a Runner with the job folders.
type jobRig struct {
	t     *testing.T
	g     *gateway.Gateway
	devs  []*demo.Device
	model *jobModel
	r     *Runner
	// data and jobs are the folders a later Runner reuses (restart).
	data, jobs string
	datasets   *dataset.Store
	client     *http.Client
	sets       int
	// serve, when set before the first job, answers the model's requests in
	// place of model.
	serve http.Handler
}

// newJobRig starts n phones, "p1" to "pn". Its Runner closes with the test.
func newJobRig(t *testing.T, n int, ropts ...func(*Options)) *jobRig {
	t.Helper()
	return newJobRigIn(t, n, t.TempDir(), t.TempDir(), t.TempDir(), ropts...)
}

func newJobRigIn(t *testing.T, n int, data, jobs, sets string, ropts ...func(*Options)) *jobRig {
	t.Helper()
	rig := &jobRig{t: t, model: &jobModel{fails: map[string]int{}, errs: map[string]int{}}, data: data, jobs: jobs, datasets: dataset.Open(sets, nil)}
	for i := 1; i <= n; i++ {
		rig.devs = append(rig.devs, demo.NewDevice("p"+strconv.Itoa(i), "Phone "+strconv.Itoa(i), driver.Android))
	}
	gopts := rigGatewayOptions(rig.devs...)
	gopts.DataDir = data
	if rigGateway != nil {
		rigGateway(&gopts)
	}
	g, err := gateway.New(gopts)
	if err != nil {
		t.Fatal(err)
	}
	rig.g = g
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rig.serve != nil {
			rig.serve.ServeHTTP(w, r)
			return
		}
		rig.model.ServeHTTP(w, r)
	}))
	rig.client = srv.Client()
	old := ai.AnthropicURL
	ai.AnthropicURL = srv.URL
	ro := Options{Server: mcp.New(g, "test"), Version: "test", HTTPClient: srv.Client(), Tasks: g, Phones: g, JobsDir: jobs, Datasets: rig.datasets,
		Key: func(context.Context, string) (string, error) { return testKey, nil }}
	for _, f := range ropts {
		f(&ro)
	}
	rig.datasets = ro.Datasets
	rig.r = New(ro)
	t.Cleanup(func() {
		rig.r.Close()
		srv.Close()
		ai.AnthropicURL = old
		g.Close()
	})
	eventually(t, "the phones", func() bool { return len(g.Devices()) == n })
	return rig
}

// restart closes the Runner and starts another over the same folders.
func (rig *jobRig) restart(ropts ...func(*Options)) {
	rig.t.Helper()
	rig.r.Close()
	ro := Options{Server: mcp.New(rig.g, "test"), Version: "test", HTTPClient: rig.client, Tasks: rig.g, Phones: rig.g, JobsDir: rig.jobs, Datasets: rig.datasets,
		Key: func(context.Context, string) (string, error) { return testKey, nil }}
	for _, f := range ropts {
		f(&ro)
	}
	rig.r = New(ro)
}

// dataset keeps a table of one text column, Query, and returns its id.
func (rig *jobRig) dataset(queries ...string) string {
	rig.t.Helper()
	rig.sets++
	t := dataset.Table{Info: dataset.Info{Name: fmt.Sprint("Queries ", rig.sets), Columns: []dataset.Column{{Name: "Query"}}}}
	for _, q := range queries {
		t.Cells = append(t.Cells, []string{q})
	}
	info, err := rig.datasets.Save(t)
	if err != nil {
		rig.t.Fatal(err)
	}
	return info.ID
}

func (rig *jobRig) spec(datasetID string, phones ...string) JobSpec {
	return JobSpec{Dist: DistRows, Instructions: []Instruction{{Text: "Open Dinely\nSearch for {{Query}}"}},
		Source: Source{Kind: SourceDataset, Dataset: datasetID}, Target: Target{Phones: phones}}
}

// instr is an instruction of one version.
func instr(text string) []Instruction { return []Instruction{{Text: text}} }

// settled waits for the job to leave running and paused.
func (rig *jobRig) settled(id string) Job {
	rig.t.Helper()
	var j Job
	eventually(rig.t, "the job ends", func() bool {
		j, _ = rig.r.Job(id)
		return j.ID != "" && !j.State.Live()
	})
	return j
}

// typed are the texts typed on a phone.
func typed(d *demo.Device) []string {
	var out []string
	for _, in := range d.Inputs() {
		if in.Kind == "type" {
			out = append(out, in.Text)
		}
	}
	return out
}

func init() {
	// A row looks at its phones fast enough for the tests.
	jobTick = 20 * time.Millisecond
}

// jobRequest is a request to a model of the job rigs, read: the bytes, the
// decoded body, the first message's text and the assistant messages so far.
type jobRequest struct {
	raw       []byte
	body      map[string]any
	first     string
	assistant int
}

func readJobRequest(r *http.Request) jobRequest {
	q := jobRequest{}
	q.raw, _ = io.ReadAll(r.Body)
	q.body = decodeBody(q.raw)
	msgs, _ := q.body["messages"].([]any)
	for i, x := range msgs {
		x, _ := x.(map[string]any)
		if x["role"] == "assistant" {
			q.assistant++
		}
		if i == 0 {
			q.first = textOf(x["content"])
		}
	}
	return q
}

// toolNames are the names of the tools the request offers.
func (q jobRequest) toolNames() []string {
	var names []string
	tools, _ := q.body["tools"].([]any)
	for _, x := range tools {
		x, _ := x.(map[string]any)
		name, _ := x["name"].(string)
		names = append(names, name)
	}
	return names
}
