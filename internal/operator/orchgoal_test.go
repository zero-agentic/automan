package operator

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/demo"
)

// opsByRow routes an operator's request to the model of its task: a sign-in
// to the sign-in model, the rest to the job model.
func opsByRow(sr *signInRig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body := decodeBody(data)
		msgs, _ := body["messages"].([]any)
		first := ""
		if len(msgs) > 0 {
			m, _ := msgs[0].(map[string]any)
			first = textOf(m["content"])
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		if strings.Contains(first, "Sign in as") {
			sr.smodel.ServeHTTP(w, r)
			return
		}
		sr.model.ServeHTTP(w, r)
	})
}

// A goal in the person's words, on three phones: the orchestrator looks at the
// phones and the person's tables, hands a search to each phone, waits for the
// three reports, proposes the sign-in of the table's three accounts as a batch,
// which the person confirms, waits for it and finishes. The job's cost is the
// orchestrator's, the tasks' and the batch's.
func TestScenarioGoalOnThreePhones(t *testing.T) {
	sr := newSignInRig(t, 3, 3, withTranscripts(t.TempDir()))
	g := &goalRig{jobRig: sr.jobRig, stop: make(chan struct{}), opsModel: opsByRow(sr)}
	t.Cleanup(func() { close(g.stop) })
	sr.serve = g
	table := sr.table()

	var tasks []string
	var batch string
	waitFor := func(i int) turn {
		return callsFrom(func(last string) []call {
			if tasks == nil {
				tasks = idsIn(last)
			}
			return []call{tool(fmt.Sprint("w", i), waitName, map[string]any{"ids": []any{tasks[i]}})}
		})
	}
	g.play(
		calls(tool("c1", phonesName, nil)),
		calls(tool("c2", rowsName, nil)),
		calls(tool("c3", rowsName, map[string]any{"dataset": table})),
		calls(tool("c4", subagentName, subagentArgs("parallel", task("p1", "Search for pizza"), task("p2", "Search for noodles"), task("p3", "Search for sushi")))),
		waitFor(0), waitFor(1), waitFor(2),
		calls(tool("c5", batchName, map[string]any{"title": "Sign in", "instruction": signInText, "dataset": table, "phones": []any{"p1", "p2", "p3"}, "apps": []any{demo.DemoApp}})),
		callsFrom(func(last string) []call {
			return []call{tool("c6", waitName, map[string]any{"ids": []any{batchIDRe.FindString(last)}})}
		}),
		finishes("Searched three dishes and signed the three accounts in."),
	)
	spec := planSpec("Look up a dish on each phone, then sign the team's three accounts in", "p1", "p2", "p3")
	spec.Apps = []string{demo.Dinely, demo.DemoApp}
	id := g.goal(spec)
	// The batch waits for the person; they agree when they see it.
	eventually(t, "the batch is proposed", func() bool {
		kids := sr.r.children(id)
		if len(kids) == 1 {
			batch = kids[0].job.ID
		}
		return len(kids) == 1
	})
	if j, _ := sr.r.Job(batch); j.State != JobProposed {
		t.Fatalf("the proposal: %s", j.State)
	}
	if err := sr.r.ConfirmJob(batch); err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone || j.Orch.End != runtime.Done {
		t.Fatalf("job %s, orchestrator %+v", j.State, j.Orch)
	}
	if len(j.Subs) != 3 {
		t.Fatalf("%d tasks", len(j.Subs))
	}
	for i, s := range j.Subs {
		if s.State != SubDone || s.Device != fmt.Sprintf("p%d", i+1) {
			t.Errorf("task %d: %+v", i+1, s)
		}
	}
	child := sr.settled(batch)
	if child.State != JobDone || len(latest(child)) != 3 || child.Parent != id {
		t.Fatalf("the batch: %s, %d rows, parent %q", child.State, len(latest(child)), child.Parent)
	}
	// The phones were typed what the tasks and the batch had them type.
	var typedOn []string
	for _, d := range sr.devs {
		typedOn = append(typedOn, typed(d)...)
	}
	want := append(append(append([]string{"pizza", "noodles", "sushi"}, sr.accounts.emails...), sr.accounts.passwords...), sr.accounts.tokens...)
	slices.Sort(typedOn)
	slices.Sort(want)
	if !slices.Equal(typedOn, want) {
		t.Errorf("the phones were typed %d texts, want %d", len(typedOn), len(want))
	}
	// The job's cost counts all three parts.
	var subs, rows float64
	for _, s := range j.Subs {
		subs += s.Cost
	}
	for _, s := range child.Subs {
		rows += s.Cost
	}
	if j.Orch.Cost <= 0 || subs <= 0 || rows <= 0 {
		t.Errorf("costs: orchestrator %v, tasks %v, batch %v", j.Orch.Cost, subs, rows)
	}
	if got, want := sr.r.findJob(id).spent(), j.Orch.Cost+subs+rows; got < want*0.999 || got > want*1.001 {
		t.Errorf("the job cost %v, not %v", got, want)
	}

	// The orchestrator read the table.
	reqs := g.orchRequests()
	if text := lastText(reqs[3].body); !strings.Contains(text, `Password="`+sr.accounts.passwords[0]+`"`) || !strings.Contains(text, sr.accounts.emails[0]) {
		t.Errorf("rows answered %q", text)
	}
	for _, r := range reqs {
		tools, _ := r.body["tools"].([]any)
		for _, x := range tools {
			if name, _ := x.(map[string]any)["name"].(string); strings.HasPrefix(name, "phone_") {
				t.Errorf("the orchestrator has the tool %s", name)
			}
		}
	}
}
