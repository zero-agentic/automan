package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
)

// opsByRow routes an operator's request to the model of its task: a sign-in
// to the secret model, the rest to the job model.
func opsByRow(sr *secretRig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(data, &body)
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
// orchestrator's, the tasks' and the batch's; and none of the nine secret
// values, which the table holds and the batch types on the phones, is anywhere
// Automan wrote, sent or showed: the orchestrator reads the table with the
// secret columns' lock in place of their cells and never holds a grant.
func TestScenarioGoalOnThreePhones(t *testing.T) {
	logs := captureLogs(t)
	transcripts := t.TempDir()
	sr := newSecretRig(t, 3, 3, withTranscripts(transcripts))
	g := &goalRig{jobRig: sr.jobRig, stop: make(chan struct{}), opsModel: opsByRow(sr)}
	t.Cleanup(func() { close(g.stop) })
	sr.serve = g
	table := sr.table()

	var tasks []string
	var batch string
	signIn := sr.signIn("p1", "p2", "p3")
	steps := make([]any, len(signIn.Steps))
	for i, s := range signIn.Steps {
		steps[i] = s
	}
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
		calls(tool("c5", batchName, map[string]any{"title": "Sign in", "steps": steps, "dataset": table, "phones": []any{"p1", "p2", "p3"}, "apps": []any{demo.DemoApp}})),
		callsFrom(func(last string) []call {
			return []call{tool("c6", waitName, map[string]any{"ids": []any{batchIDRe.FindString(last)}})}
		}),
		finishes("Searched three dishes and signed the three accounts in."),
	)
	id, err := sr.r.StartGoal(Config{}, GoalSpec{Goal: "Look up a dish on each phone, then sign the team's three accounts in", Phones: []string{"p1", "p2", "p3"}, Apps: []string{demo.Dinely, demo.DemoApp}})
	if err != nil {
		t.Fatal(err)
	}
	// The batch waits for the person; they agree when they see it.
	eventually(t, "the batch is proposed", func() bool {
		kids := sr.r.children(id)
		if len(kids) == 1 {
			batch = kids[0].job.ID
		}
		return len(kids) == 1
	})
	if j, _ := sr.r.Job(batch); j.State != JobProposed || !j.NeedsGrant {
		t.Fatalf("the proposal: %s, needs a grant %v", j.State, j.NeedsGrant)
	}
	if err := sr.r.ConfirmJob(batch); err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone || j.Orch.End != Done {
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
	sr.mu.Lock()
	asked := len(sr.asked)
	sr.mu.Unlock()
	if asked != 1 {
		t.Errorf("the person was asked %d times", asked)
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

	// The orchestrator read the table, with locks in place of the secrets.
	reqs := g.orchRequests()
	if text := lastText(reqs[3].body); !strings.Contains(text, `Password="🔒Password"`) || !strings.Contains(text, sr.accounts.emails[0]) {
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

	// What Automan wrote, sent and showed.
	var requests [][]byte
	for _, r := range append(reqs, g.opRequests()...) {
		requests = append(requests, []byte(r.raw))
	}
	src := leakSources{
		requests: requests,
		trees:    []tree{{"transcript", transcripts}, {"gateway data", sr.data}, {"job file", sr.jobs}, {"dataset file", sr.setsDir}},
		texts:    map[string]string{"log": logs.String()},
	}
	for _, job := range sr.r.Jobs() {
		whole, err := json.Marshal(job)
		if err != nil {
			t.Fatal(err)
		}
		src.texts["job "+job.ID] = string(whole)
		if job.Goal == "" {
			src.texts["export "+job.ID] = string(job.CSV())
		}
	}
	history, err := sr.g.History(context.Background(), gateway.HistoryQuery{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	hjson, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	src.texts["history rows"] = string(hjson)
	for _, d := range sr.devs {
		st, _ := sr.r.Status(d.Info().ID)
		log, _ := json.Marshal(st.Log)
		src.texts["status "+d.Info().ID] = st.Task + st.Summary + Describe(st) + string(log)
	}
	arts, err := src.artifacts()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, a := range arts {
		kinds[a.kind]++
	}
	// A check that looked at little would pass for nothing: the orchestrator's
	// ten requests, the operators', the orchestrator's transcript and those
	// of the three tasks and the three rows.
	if kinds["model request"] < len(reqs)+3*3+3*8 || kinds["transcript"] != 7 || kinds["job file"] < 2 || kinds["dataset file"] < 2 ||
		kinds["gateway data"] == 0 || len(logs.String()) == 0 || len(history) != 6 {
		t.Fatalf("what was looked at: %v, %d history rows, %d bytes of log", kinds, len(history), len(logs.String()))
	}
	label := func(i int) string {
		if i < 3 {
			return fmt.Sprintf("the password of row %d", i+1)
		}
		return fmt.Sprintf("the token of row %d", i-2)
	}
	if got := leaks(arts, sr.accounts.values(), label); len(got) != 0 {
		t.Errorf("%d leaks, the first:\n%s", len(got), strings.Join(got[:min(len(got), 12)], "\n"))
	}
}
