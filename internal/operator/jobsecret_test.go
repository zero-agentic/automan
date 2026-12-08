package operator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/api/apitest"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/secret"
)

// secretModel is a model that signs in to the Demo App and saves a developer
// token for the row it is given, from the row's words alone: it is told the
// email and the secret columns by name, and never holds a value. A row whose
// email is in fails fails that many attempts first, one in errs meets that
// many errors of the model service. Every request it gets
// is kept, as the bytes that came.
type secretModel struct {
	mu       sync.Mutex
	bodies   [][]byte
	fails    map[string]int
	errs     map[string]int
	tools    []string
	firsts   []string
	finishes []string // the summaries it finished with
	// hold, when set, makes a row's second request wait for it to close.
	hold chan struct{}
	// says is added to every summary: what a model that knew a value would say.
	says string
	// thinks is what it writes before each call, and idle, when set, is all it
	// writes: no call, so that the row goes idle. reasons is what it thinks
	// before each call.
	thinks, idle, reasons string
}

var (
	emailRe  = regexp.MustCompile(`Sign in as (\S+)`)
	regionRe = regexp.MustCompile(`in region (\S+)`)
)

// strings collects every string in a decoded message, in order.
func strs(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case []any:
		for _, e := range x {
			strs(e, out)
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			strs(x[k], out)
		}
	}
}

// refFor is the ref of the newest element named label in the conversation.
func refFor(body map[string]any, label string) int {
	msgs, _ := body["messages"].([]any)
	re := regexp.MustCompile(`\[(\d+)\] \w+ "` + regexp.QuoteMeta(label))
	for i := len(msgs) - 1; i >= 0; i-- {
		var texts []string
		strs(msgs[i], &texts)
		for _, s := range slices.Backward(texts) {
			if m := re.FindStringSubmatch(s); m != nil {
				n, _ := strconv.Atoi(m[1])
				return n
			}
		}
	}
	return 0
}

func (m *secretModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := readJobRequest(r)
	data, body, first, assistant := q.raw, q.body, q.first, q.assistant
	email := ""
	if e := emailRe.FindStringSubmatch(first); e != nil {
		email = e[1]
	}
	attempt := 1
	if a := attemptRe.FindStringSubmatch(first); a != nil {
		attempt, _ = strconv.Atoi(a[1])
	}
	m.mu.Lock()
	m.bodies = append(m.bodies, data)
	if assistant == 0 {
		m.firsts = append(m.firsts, first)
		if m.tools == nil {
			m.tools = q.toolNames()
		}
	}
	fail, broken := attempt <= m.fails[email], attempt <= m.errs[email]
	hold, says, thinks, idle, reasons := m.hold, m.says, m.thinks, m.idle, m.reasons
	m.mu.Unlock()
	if assistant == 1 && hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	tap := func(id, label string) map[string]any {
		return use(id, "phone_tap", map[string]any{"ref": refFor(body, label)})
	}
	column := func(id, label, column string) map[string]any {
		return use(id, "phone_type", map[string]any{"ref": refFor(body, label), "column": column})
	}
	if assistant == 0 && broken {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"overloaded"}}`))
		return
	}
	var out map[string]any
	switch {
	case idle != "":
		out = message("end_turn", 100, say(idle))
	case assistant == 0 && fail:
		out = message("tool_use", 100, use("c0", finishName, map[string]any{"outcome": "failed", "summary": "Could not sign in " + email}))
	case assistant == 0:
		out = message("tool_use", 100, use("c0", "phone_launch", map[string]any{"app": demo.DemoApp}))
	case assistant == 1:
		out = message("tool_use", 100, use("c1", "phone_type", map[string]any{"ref": refFor(body, "Email"), "text": email}))
	case assistant == 2:
		out = message("tool_use", 100, column("c2", "Password", "Password"))
	case assistant == 3:
		out = message("tool_use", 100, tap("c3", "Sign in"))
	case assistant == 4:
		out = message("tool_use", 100, tap("c4", "Developer"))
	case assistant == 5:
		out = message("tool_use", 100, column("c5", "Developer token", "API Token"))
	case assistant == 6:
		region := "US"
		if r := regionRe.FindStringSubmatch(first); r != nil {
			region = r[1]
		}
		out = message("tool_use", 100, tap("c6", region))
	case assistant == 7:
		out = message("tool_use", 100, tap("c7", "Save"))
	default:
		summary := "Signed in as " + email + ". " + lastText(body) + says
		m.mu.Lock()
		m.finishes = append(m.finishes, summary)
		m.mu.Unlock()
		out = message("tool_use", 100, use("c8", finishName, map[string]any{"outcome": "done", "summary": summary}))
	}
	if thinks != "" && out["stop_reason"] == "tool_use" {
		out["content"] = append([]map[string]any{say(thinks)}, out["content"].([]map[string]any)...)
	}
	if reasons != "" && out["stop_reason"] == "tool_use" {
		out["content"] = append([]map[string]any{thinking(reasons)}, out["content"].([]map[string]any)...)
	}
	apitest.JSON(w, r, out)
}

// setHold makes the second request of every row wait for ch to close; nil lets
// them go on.
func (m *secretModel) setHold(ch chan struct{}) {
	m.mu.Lock()
	m.hold = ch
	m.mu.Unlock()
}

// requests are the bytes of every request the model got.
func (m *secretModel) requests() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.bodies)
}

// accounts is the table of the secret-column tests: the rows' emails are text,
// their passwords and tokens are secret columns and each value is its own,
// so that a row that types another's shows.
type accounts struct {
	emails, passwords, tokens []string
}

func newAccounts(n int) accounts {
	var a accounts
	for i := 1; i <= n; i++ {
		a.emails = append(a.emails, fmt.Sprintf("user%02d@example.test", i))
		a.passwords = append(a.passwords, fmt.Sprintf("pw%02d-Zk%dQ!x", i, 7*i+3))
		a.tokens = append(a.tokens, fmt.Sprintf("tok_%02d_9fA%dd2", i, 11*i+5))
	}
	return a
}

// values are all the secret values, each of the passwords then the tokens.
func (a accounts) values() []string { return append(slices.Clone(a.passwords), a.tokens...) }

// label names the value at i of values, for a report that never prints one.
func (a accounts) label(i int) string {
	if i < len(a.passwords) {
		return fmt.Sprintf("the password of row %d", i+1)
	}
	return fmt.Sprintf("the token of row %d", i-len(a.passwords)+1)
}

// csv is the table as a file whose Password and API Token columns the dataset
// seals.
func (a accounts) csv() []byte {
	var b strings.Builder
	b.WriteString("Email,Password,API Token,Region\n")
	for i := range a.emails {
		fmt.Fprintf(&b, "%s,%s,%s,%s\n", a.emails[i], a.passwords[i], a.tokens[i], []string{"US", "EU", "Asia"}[i%3])
	}
	return []byte(b.String())
}

// secretRig is a job rig whose datasets seal secret columns under keys, whose
// model is a secretModel and whose phones let a job type passwords.
type secretRig struct {
	*jobRig
	keys     *secret.Memory
	smodel   *secretModel
	accounts accounts
	tableID  string
	setsDir  string // the datasets' folder
	mu       sync.Mutex
	asked    []string // the reasons the person was asked to confirm
}

// newSecretRig starts n phones for a table of rows accounts; the person
// confirms every unlock.
func newSecretRig(t *testing.T, n, rows int, ropts ...func(*Options)) *secretRig {
	t.Helper()
	sr := &secretRig{keys: &secret.Memory{}, smodel: &secretModel{fails: map[string]int{}, errs: map[string]int{}}, accounts: newAccounts(rows)}
	sr.keys.Confirm = func(reason string) error {
		sr.mu.Lock()
		sr.asked = append(sr.asked, reason)
		sr.mu.Unlock()
		return nil
	}
	sets := t.TempDir()
	sr.setsDir = sets
	opts := append([]func(*Options){func(o *Options) { o.Datasets = dataset.Open(sets, sr.keys) }}, ropts...)
	sr.jobRig = newJobRigIn(t, n, t.TempDir(), t.TempDir(), sets, opts...)
	sr.jobRig.serve = sr.smodel
	if err := sr.g.Policy().SetPhoneCredentials(true); err != nil {
		t.Fatal(err)
	}
	for _, d := range sr.devs {
		if err := d.InstallPackage(context.Background(), []string{apk(t)}); err != nil {
			t.Fatal(err)
		}
	}
	return sr
}

// table keeps the accounts as a dataset and returns its id.
func (sr *secretRig) table() string {
	sr.t.Helper()
	if sr.tableID != "" {
		return sr.tableID
	}
	t, err := parseSecret("Accounts.csv", sr.accounts.csv())
	if err != nil {
		sr.t.Fatal(err)
	}
	info, err := sr.datasets.Save(t)
	if err != nil {
		sr.t.Fatal(err)
	}
	sr.tableID = info.ID
	return info.ID
}

// signIn is the job: sign in to the Demo App, which the phones have, and save
// its token, with the grant for the Demo App.
func (sr *secretRig) signIn(phones ...string) JobSpec {
	return JobSpec{Title: "Sign in", Dist: DistRows, Instructions: instr(signInText), Source: Source{Kind: SourceDataset, Dataset: sr.table()},
		Target: Target{Phones: phones}, Apps: []string{demo.DemoApp}, Concurrency: len(phones)}
}

// signInText is signIn's instruction.
const signInText = "Open the Demo App\nSign in as {{Email}} with the password {{Password}}\nOpen Developer, set the token {{API Token}} in region {{Region}} and Save"

// installing is spec for phones that do not have the Demo App: the job
// installs it from its file, and clears its data after each row.
func (sr *secretRig) installing(spec JobSpec) JobSpec {
	sr.t.Helper()
	in, err := ReadInstall(apk(sr.t))
	if err != nil {
		sr.t.Fatal(err)
	}
	spec.Apps, spec.Install, spec.ClearAfterRow = nil, &in, true
	return spec
}

// apk is the Demo App's package.
func apk(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../apppkg/testdata/automan-test-1.apk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	return p
}

// sources are what Automan wrote and showed of the jobs: its folders, and the
// texts of the jobs, their exports, the history and the phones' statuses.
// The caller adds the rest. The model's requests are not here: they carry what
// the model said itself.
func (sr *secretRig) sources(t *testing.T, transcripts string, jobs ...Job) leakSources {
	t.Helper()
	src := leakSources{
		trees: []tree{{"transcript", transcripts}, {"gateway data", sr.data}, {"job file", sr.jobs}, {"dataset file", sr.setsDir}},
		texts: map[string]string{},
	}
	for _, j := range jobs {
		whole, err := json.Marshal(j)
		if err != nil {
			t.Fatal(err)
		}
		src.texts["job "+j.ID] = string(whole)
		if !j.Planned() {
			src.texts["export csv "+j.ID] = string(j.CSV())
			src.texts["export json "+j.ID] = string(mustExport(t, j))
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
		st, _ := rowOn(sr.r, d.Info().ID)
		log, _ := json.Marshal(st.Log)
		src.texts["status "+d.Info().ID] = st.Task + st.Summary + Describe(st) + string(log)
	}
	return src
}

// noLeaks reports, by label, each place in src that holds a secret value of
// the table, and returns what it looked at.
func (sr *secretRig) noLeaks(t *testing.T, src leakSources) []artifact {
	t.Helper()
	// The runner may still be writing a file once the job has ended, and
	// Windows opens none while it is written or replaced: read again until
	// every file reads.
	var arts []artifact
	var err error
	if !poll(t, "every file reads", func() bool { arts, err = src.artifacts(); return err == nil }) {
		t.Fatal(err)
	}
	if got := leaks(arts, sr.accounts.values(), sr.accounts.label); len(got) != 0 {
		t.Errorf("%d leaks, the first:\n%s", len(got), strings.Join(got[:min(len(got), 12)], "\n"))
	}
	return arts
}

// looked counts what a leak check looked at, by kind: a check that looked at
// little would pass for nothing.
func looked(arts []artifact) map[string]int {
	kinds := map[string]int{}
	for _, a := range arts {
		kinds[a.kind]++
	}
	return kinds
}

// parseSecret is dataset.ParseText with the columns whose header looks
// secret made secret.
func parseSecret(name string, data []byte) (dataset.Table, error) {
	t, err := dataset.ParseText(name, data)
	if err != nil {
		return t, err
	}
	for i, c := range t.Columns {
		if dataset.LooksSecret(c.Name) {
			if t, err = t.SetKind(i, dataset.KindSecret); err != nil {
				return t, err
			}
		}
	}
	return t, nil
}
