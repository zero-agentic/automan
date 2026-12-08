package operator

import (
	"context"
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
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// signInModel is a model that signs in to the Demo App and saves a developer
// token for the row it is given, from the row's words alone. A row whose
// email is in fails fails that many attempts first, one in errs meets that
// many errors of the model service. Every request it gets is kept, as the
// bytes that came.
type signInModel struct {
	mu     sync.Mutex
	bodies [][]byte
	fails  map[string]int
	errs   map[string]int
	tools  []string
	// hold, when set, makes a row's second request wait for it to close.
	hold chan struct{}
}

var (
	emailRe    = regexp.MustCompile(`Sign in as (\S+)`)
	passwordRe = regexp.MustCompile(`with the password (\S+)`)
	tokenRe    = regexp.MustCompile(`set the token (\S+)`)
	regionRe   = regexp.MustCompile(`in region (\S+)`)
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

// match is the first group of re in s, or "".
func match(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func (m *signInModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := readJobRequest(r)
	data, body, first, assistant := q.raw, q.body, q.first, q.assistant
	email := match(emailRe, first)
	attempt := 1
	if a := attemptRe.FindStringSubmatch(first); a != nil {
		attempt, _ = strconv.Atoi(a[1])
	}
	m.mu.Lock()
	m.bodies = append(m.bodies, data)
	if assistant == 0 && m.tools == nil {
		m.tools = q.toolNames()
	}
	fail, broken := attempt <= m.fails[email], attempt <= m.errs[email]
	hold := m.hold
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
	typ := func(id, label, text string) map[string]any {
		return use(id, "phone_type", map[string]any{"ref": refFor(body, label), "text": text})
	}
	if assistant == 0 && broken {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"overloaded"}}`))
		return
	}
	var out map[string]any
	switch {
	case assistant == 0 && fail:
		out = message("tool_use", 100, use("c0", finishName, map[string]any{"outcome": "failed", "summary": "Could not sign in " + email}))
	case assistant == 0:
		out = message("tool_use", 100, use("c0", "phone_launch", map[string]any{"app": demo.DemoApp}))
	case assistant == 1:
		out = message("tool_use", 100, typ("c1", "Email", email))
	case assistant == 2:
		out = message("tool_use", 100, typ("c2", "Password", match(passwordRe, first)))
	case assistant == 3:
		out = message("tool_use", 100, tap("c3", "Sign in"))
	case assistant == 4:
		out = message("tool_use", 100, tap("c4", "Developer"))
	case assistant == 5:
		out = message("tool_use", 100, typ("c5", "Developer token", match(tokenRe, first)))
	case assistant == 6:
		region := "US"
		if r := match(regionRe, first); r != "" {
			region = r
		}
		out = message("tool_use", 100, tap("c6", region))
	case assistant == 7:
		out = message("tool_use", 100, tap("c7", "Save"))
	default:
		summary := "Signed in as " + email + ". " + lastText(body)
		out = message("tool_use", 100, use("c8", finishName, map[string]any{"outcome": "done", "summary": summary}))
	}
	apitest.JSON(w, r, out)
}

// setHold makes the second request of every row wait for ch to close; nil lets
// them go on.
func (m *signInModel) setHold(ch chan struct{}) {
	m.mu.Lock()
	m.hold = ch
	m.mu.Unlock()
}

// requests are the bytes of every request the model got.
func (m *signInModel) requests() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.bodies)
}

// accounts is the table of the sign-in tests: each row's email, password and
// token are its own, so that a row that types another's shows.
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

// csv is the table as a file.
func (a accounts) csv() []byte {
	var b strings.Builder
	b.WriteString("Email,Password,API Token,Region\n")
	for i := range a.emails {
		fmt.Fprintf(&b, "%s,%s,%s,%s\n", a.emails[i], a.passwords[i], a.tokens[i], []string{"US", "EU", "Asia"}[i%3])
	}
	return []byte(b.String())
}

// signInRig is a job rig whose model is a signInModel and whose person
// always allows typing into the Demo App's password fields.
type signInRig struct {
	*jobRig
	smodel   *signInModel
	accounts accounts
	tableID  string
}

// newSignInRig starts n phones for a table of rows accounts.
func newSignInRig(t *testing.T, n, rows int, ropts ...func(*Options)) *signInRig {
	t.Helper()
	sr := &signInRig{smodel: &signInModel{fails: map[string]int{}, errs: map[string]int{}}, accounts: newAccounts(rows)}
	sets := t.TempDir()
	opts := append([]func(*Options){func(o *Options) { o.Datasets = dataset.Open(sets) }}, ropts...)
	sr.jobRig = newJobRigIn(t, n, t.TempDir(), t.TempDir(), sets, opts...)
	sr.jobRig.serve = sr.smodel
	if err := sr.g.Policy().SetPhoneCredentials(true); err != nil {
		t.Fatal(err)
	}
	if _, err := sr.g.Policy().Exempt([]string{policy.RuleCredentials}, screen.App{ID: demo.DemoApp, Name: "Demo App"}); err != nil {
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
func (sr *signInRig) table() string {
	sr.t.Helper()
	if sr.tableID != "" {
		return sr.tableID
	}
	t, err := dataset.ParseText("Accounts.csv", sr.accounts.csv())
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
// its token.
func (sr *signInRig) signIn(phones ...string) JobSpec {
	return JobSpec{Title: "Sign in", Dist: DistRows, Instructions: instr(signInText), Source: Source{Kind: SourceDataset, Dataset: sr.table()},
		Target: Target{Phones: phones}, Apps: []string{demo.DemoApp}, Concurrency: len(phones)}
}

// signInText is signIn's instruction.
const signInText = "Open the Demo App\nSign in as {{Email}} with the password {{Password}}\nOpen Developer, set the token {{API Token}} in region {{Region}} and Save"

// installing is spec for phones that do not have the Demo App: the job
// installs it from its file, and clears its data after each row.
func (sr *signInRig) installing(spec JobSpec) JobSpec {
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
