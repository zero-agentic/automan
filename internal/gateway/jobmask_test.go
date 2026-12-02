package gateway

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/ocr"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

func masksOf(cells map[string]string) []Mask {
	var out []Mask
	for col, text := range cells {
		out = append(out, Mask{Label: col, Value: secret.NewValue(col, text)})
	}
	return out
}

// The longest value wins where one holds another, whatever the order the job
// gives them in; an empty value matches nothing.
func TestMaskText(t *testing.T) {
	long, short := "tok_live_abcdef", "tok_live_"
	for _, c := range []struct {
		name  string
		cells map[string]string
		text  string
		want  string
	}{
		{"one value, twice", map[string]string{"A": "hunter22"}, "hunter22 and hunter22", "🔒A and 🔒A"},
		{"the longer holds the shorter", map[string]string{"Short": short, "Long": long}, "key " + long + "!", "key 🔒Long!"},
		{"the shorter alone", map[string]string{"Short": short, "Long": long}, "key " + short + "zz", "key 🔒Shortzz"},
		{"no value", map[string]string{"A": "hunter22"}, "nothing here", "nothing here"},
		{"an empty value", map[string]string{"A": "", "B": "hunter22"}, "a b hunter22", "a b 🔒B"},
		{"no masks", nil, "hunter22", "hunter22"},
	} {
		for range 3 { // map order differs between runs
			if got := maskText(masksOf(c.cells), c.text); got != c.want {
				t.Errorf("%s: %q, want %q", c.name, got, c.want)
			}
		}
	}
}

// Elements are masked in label, content and hint, marked for the covers of
// pictures, and the driver's own slice is left as it was.
func TestMaskElements(t *testing.T) {
	masks := masksOf(map[string]string{"API Token": jobToken})
	els := []screen.Element{
		{Label: "Home"},
		{Label: "Token, " + jobToken, Content: jobToken, Hint: "Token"},
		{Label: "Paste", Hint: jobToken},
	}
	got, n := maskElements(masks, els)
	if n != 2 || got[0].Masked || !got[1].Masked || !got[2].Masked {
		t.Fatalf("masked %d: %+v", n, got)
	}
	for _, e := range got {
		if strings.Contains(e.Label+e.Content+e.Hint, jobToken) {
			t.Errorf("a value is left: %+v", e)
		}
	}
	if got[1].Content != "🔒API Token" || !strings.Contains(els[1].Label, jobToken) {
		t.Errorf("content %q, the input's label %q", got[1].Content, els[1].Label)
	}
	if same, n := maskElements(masks, els[:1]); n != 0 || &same[0] != &els[0] {
		t.Errorf("an untouched slice is copied")
	}
}

// phoneShows makes every read of the phone hold els and evs besides the
// screen.
func phoneShows(hd *hookDev, els []screen.Element, evs ...screen.Event) {
	hd.setObserve(func(sc *screen.Screen) {
		sc.Elements = append(sc.Elements, els...)
		sc.Events = append(sc.Events, evs...)
	})
}

// secretLine is where the tests' phones show a value: a line at 100,1600,
// 800x100 of the 1080x2400 screen.
func secretLine(label string) screen.Element {
	return screen.Element{Role: screen.RoleText, Label: label, Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1600, W: 800, H: 100}}
}

// secretPoint is the middle of secretLine.
var secretPoint = screen.Point{X: 500, Y: 1650}

// everyView is what the agent's calls give back of the screen: the screens,
// diffs, events and messages of several reads, with the fields the agent
// never sees as well.
func everyView(res ...*Result) string {
	var b strings.Builder
	for _, r := range res {
		if r.Screen != nil {
			b.WriteString(r.Screen.Render() + "\n")
			for _, e := range r.Screen.Elements {
				fmt.Fprintf(&b, "%s\n%s\n", e.Content, e.Hint)
			}
		}
		fmt.Fprintf(&b, "%s\n%s\n%s\n", strings.Join(r.Diff, "\n"), r.Message, r.Note)
		for _, st := range r.Steps {
			b.WriteString(everyView(st))
		}
	}
	return b.String()
}

// historyText is what the history of a session's task keeps of the screens.
func historyText(t *testing.T, g *Gateway) string {
	t.Helper()
	g.Flush()
	tasks, err := g.History(context.Background(), HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if len(tasks) == 0 {
		t.Fatal("no task in history")
	}
	for _, task := range tasks {
		steps, err := g.store.Steps(context.Background(), task.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range steps {
			fmt.Fprintf(&b, "%s\n%s\n%s\n%s\n", st.Text, st.Args, st.Intent, st.ScreenText)
		}
	}
	return b.String()
}

// A value the phone shows, anywhere a read holds text, never reaches a job's
// session, its history or its kept screens; any other session reads the
// phone as it is.
func TestJobReadsMaskTheValues(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		els    []screen.Element
		evs    []screen.Event
		secret string
	}{
		{"a label", []screen.Element{secretLine("Account token " + jobToken)}, nil, jobToken},
		{"a field's content and hint", []screen.Element{{Role: screen.RoleInput, Label: "Token, " + jobToken, Content: jobToken, Hint: "Token",
			Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1000, W: 800, H: 100}}}, nil, jobToken},
		{"a hint", []screen.Element{{Role: screen.RoleInput, Label: "Paste it", Hint: jobToken, Source: screen.SourceTree,
			Bounds: screen.Rect{X: 100, Y: 1000, W: 800, H: 100}}}, nil, jobToken},
		{"an OCR line", []screen.Element{{Role: screen.RoleText, Label: "token " + jobToken, Source: screen.SourceOCR,
			Bounds: screen.Rect{X: 100, Y: 1000, W: 800, H: 100}}}, nil, jobToken},
		{"a toast", nil, []screen.Event{{Kind: screen.EventToast, Text: "Saved " + jobToken}}, jobToken},
		{"a notification", nil, []screen.Event{{Kind: screen.EventNotification, App: "Dinely", Text: "Your key " + jobToken}}, jobToken},
		{"another column's value", []screen.Element{secretLine("Password " + jobPassword)}, nil, jobPassword},
		{"two values in a line", []screen.Element{secretLine(jobToken + " / " + jobPassword)}, nil, jobToken},
	} {
		for _, job := range []bool{true, false} {
			g, hd, _, _ := jobGateway(t)
			phoneShows(hd, c.els, c.evs...)
			var s *Session
			if job {
				s = jobSession(t, g, 1)
			} else {
				s = pilotSession(t, g, "Read")
			}
			first := s.Observe(ctx, ObserveRequest{})
			waited := s.WaitFor(ctx, WaitForRequest{Text: "no such text", TimeoutMS: 50})
			withOCR := s.Observe(ctx, ObserveRequest{OCR: true})
			batch := s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "key", Key: "back"}}})
			// What the agent asks for in wait_for is its own text: checked last.
			seen := everyView(first, waited, withOCR, batch) + historyText(t, g)
			found := s.WaitFor(ctx, WaitForRequest{Text: c.secret, TimeoutMS: 50})
			if got := strings.Contains(seen, c.secret); got == job {
				t.Errorf("%s, job %v: a value in what the agent and history keep is %v\n%s", c.name, job, got, seen)
			}
			if found.Matched == nil || (job && *found.Matched) {
				t.Errorf("%s, job %v: wait_for the value matched %v", c.name, job, *found.Matched)
			}
		}
	}
}

// A read that comes after the job's lease ended, to confirm a picture, is
// masked as well.
func TestJobReadsAfterTheLeaseEndedAreMasked(t *testing.T) {
	ctx := context.Background()
	g, hd, _, _ := jobGateway(t)
	phoneShows(hd, []screen.Element{secretLine("Key " + jobToken)})
	s := jobSession(t, g, 1)
	s.Release(ctx, ReleaseRequest{})
	g.mu.Lock()
	d := g.devices["pixel"]
	g.mu.Unlock()
	cur, err := g.observe(ctx, d, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cur.Render(), jobToken) {
		t.Errorf("an unmasked read:\n%s", cur.Render())
	}
	// Another job-less session reads it as it is again.
	o := pilotSession(t, g, "Read")
	if res := o.Observe(ctx, ObserveRequest{}); !strings.Contains(res.Screen.Render(), jobToken) {
		t.Errorf("masked for a session that is not a job's:\n%s", res.Screen.Render())
	}
}

// What a result says passes the masks too: a driver's error that quotes what
// the field held.
func TestJobResultMessagesMasked(t *testing.T) {
	ctx := context.Background()
	for _, job := range []bool{true, false} {
		g, hd, _, _ := jobGateway(t)
		hd.mu.Lock()
		hd.onType = func(string) error { return fmt.Errorf("the field already holds %s", jobToken) }
		hd.mu.Unlock()
		var s *Session
		if job {
			s = jobSession(t, g, 1)
		} else {
			s = pilotSession(t, g, "Type")
		}
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
		field := ref(t, s.Observe(ctx, ObserveRequest{}), "Token")
		single := s.Act(ctx, Call{}, Action{Tool: "type", Ref: field, Text: "hello"})
		batch := s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "type", Ref: field, Text: "hello"}}})
		seen := everyView(single, batch)
		if !strings.Contains(seen, "already holds") {
			t.Fatalf("job %v: the driver's error is not in the messages: %q, %q", job, single.Message, batch.Message)
		}
		if got := strings.Contains(seen, jobToken); got == job {
			t.Errorf("job %v: a value in the messages is %v: %q, %q", job, got, single.Message, batch.Message)
		}
	}
}

// read_list's lines are masked, and so are the transcript's kept lines.
func TestJobReadListMasked(t *testing.T) {
	base := demo.NewDevice("pixel", "Pixel 9", driver.Android)
	dev := &readListDevice{Device: base, pages: [][]string{
		{"first long title", "api key " + jobToken, "second long title"},
		{"api key " + jobToken, "second long title", "password " + jobPassword, "third long title"},
	}}
	g := newDevGateway(t, base, dev)
	g.SetJobs(newFakeJobs())
	s := jobSession(t, g, 1)
	listRef := 0
	for _, e := range s.Observe(context.Background(), ObserveRequest{}).Screen.Elements {
		if e.Role == screen.RoleList {
			listRef = e.Ref
		}
	}
	res := s.ReadList(context.Background(), ReadListRequest{
		Ref: listRef, MaxScreens: 2, MaxMS: 5000, OCR: "off", ScrollPercent: 60,
	})
	if res.IsError() || res.Scan == nil || res.Kept == nil || res.Kept.Scan == nil {
		t.Fatalf("read: %+v", res)
	}
	var lines []string
	for _, sc := range []*ScanView{res.Scan, res.Kept.Scan} {
		for _, page := range sc.Sections {
			lines = append(lines, page.Lines...)
		}
	}
	all := strings.Join(lines, "\n") + res.Message
	for _, secret := range []string{jobToken, jobPassword} {
		if strings.Contains(all, secret) {
			t.Errorf("a value in read_list:\n%s", all)
		}
	}
	if !strings.Contains(all, "api key 🔒API Token") || !strings.Contains(all, "password 🔒Password") {
		t.Errorf("the lines do not show the masks:\n%s", all)
	}
}

// A screenshot is covered where a read places a value, whatever the setting
// of one-time codes, covered where the picture shows one, and withheld when
// a value has no place; a session that is not a job's gets the picture as it
// is.
func TestJobScreenshotsCoverTheValues(t *testing.T) {
	ctx := context.Background()
	pic := ocr.Line{Text: "key " + jobToken, Confidence: 1, X: 0.1, Y: 0.8, W: 0.5, H: 0.03}
	for _, c := range []struct {
		name    string
		job     bool
		els     []screen.Element
		picture []ocr.Line // what this computer reads in the picture
		covered bool       // the screenshot is covered at the value's place
		without bool       // there is no screenshot
	}{
		{name: "a read places it", job: true, els: []screen.Element{secretLine("key " + jobToken)}, covered: true},
		{name: "only the picture shows it", job: true, picture: []ocr.Line{pic}, covered: true},
		{name: "no place, and the picture cannot be read", job: true,
			els: []screen.Element{{Role: screen.RoleText, Label: "key " + jobToken, Source: screen.SourceTree}}, without: true},
		{name: "not a job's session", els: []screen.Element{secretLine("key " + jobToken)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, hd, _, _ := jobGateway(t)
			if err := g.Policy().SetHideCodes(false); err != nil {
				t.Fatal(err)
			}
			phoneShows(hd, c.els)
			if len(c.picture) > 0 {
				pictureText(t, c.picture...)
			}
			var s *Session
			if c.job {
				s = jobSession(t, g, 1)
			} else {
				s = pilotSession(t, g, "Look")
			}
			res := s.Observe(ctx, ObserveRequest{Screenshot: true})
			mustStatus(t, res, StatusSettled)
			switch {
			case c.without:
				if res.Screenshot != nil || !strings.Contains(res.Message, "No screenshot: a secret of the job may be on the screen") {
					t.Errorf("a screenshot with a value of no place: %q", res.Message)
				}
				return
			case res.Screenshot == nil:
				t.Fatalf("no screenshot: %s", res.Message)
			}
			p := secretPoint
			if len(c.picture) > 0 {
				p = screen.Point{X: 380, Y: 1956}
			}
			if got := covered(res.Screenshot.At(p.X, p.Y)); got != c.covered {
				t.Errorf("covered %v, want %v", got, c.covered)
			}
			if got := strings.Contains(res.Message, "the job's secrets"); got != c.covered {
				t.Errorf("message %q", res.Message)
			}
			if covered(res.Screenshot.At(100, 52)) {
				t.Errorf("the clock is covered")
			}
		})
	}
}

// History's screenshots are covered the same way, whatever the setting of
// one-time codes, and none is kept of a screen with a value of no place.
func TestJobHistoryShotsCoverTheValues(t *testing.T) {
	ctx := context.Background()
	g, hd, _, _ := jobGateway(t, func(o *Options) { o.NoScreenshots = false })
	if err := g.Policy().SetHideCodes(false); err != nil {
		t.Fatal(err)
	}
	s := jobSession(t, g, 1)
	g.Flush()
	phoneShows(hd, []screen.Element{secretLine("key " + jobToken)})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	g.Flush()
	mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusSettled) // confirms the picture
	steps := toolSteps(t, g, "Row 1", "phone_launch")
	if len(steps) != 1 || steps[0].After == "" {
		t.Fatalf("steps: %+v", steps)
	}
	img := mediaImage(t, g, steps[0].After)
	if x, y := at(img, secretPoint); !covered(img.At(x, y)) {
		t.Errorf("the value is not covered in history: %v", img.At(x, y))
	}
	if x, y := at(img, screen.Point{X: 100, Y: 52}); covered(img.At(x, y)) {
		t.Error("the clock is covered in history")
	}
	if text := historyText(t, g); strings.Contains(text, jobToken) {
		t.Errorf("a value in history:\n%s", text)
	}

	// A value with no place: the step keeps no picture.
	phoneShows(hd, []screen.Element{{Role: screen.RoleText, Label: "key " + jobToken, Source: screen.SourceTree}})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "key", Key: "home"}), StatusSettled)
	g.Flush()
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	g.Flush()
	mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusSettled)
	steps = toolSteps(t, g, "Row 1", "phone_launch")
	if len(steps) != 2 || steps[1].After != "" {
		t.Errorf("a picture with a value of no place was kept: %+v", steps)
	}
}

// growResult gives every pointer, slice and map of v an element, so that a
// walk reaches every field; a type is entered twice at most (Steps, Kept).
func growResult(v reflect.Value, depth map[reflect.Type]int) {
	switch v.Kind() {
	case reflect.Pointer:
		t := v.Type().Elem()
		if depth[t] >= 2 || t.Kind() != reflect.Struct {
			return
		}
		depth[t]++
		defer func() { depth[t]-- }()
		v.Set(reflect.New(t))
		growResult(v.Elem(), depth)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		growResult(v.Index(0), depth)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				growResult(v.Field(i), depth)
			}
		}
	}
}

// resultStrings calls fn with every plain string field of v, reached through
// exported fields, pointers and slices, and the name of the outermost field
// tagged mask:"-" it is in, "" when none.
func resultStrings(v reflect.Value, path, exempt string, fn func(path string, s reflect.Value, exempt string)) {
	switch v.Kind() {
	case reflect.String:
		if v.Type() == stringType {
			fn(path, v, exempt)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			resultStrings(v.Elem(), path, exempt, fn)
		}
	case reflect.Slice:
		for i := range v.Len() {
			resultStrings(v.Index(i), fmt.Sprintf("%s[%d]", path, i), exempt, fn)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				ex := exempt
				if ex == "" && f.Tag.Get("mask") == "-" {
					ex = f.Name
				}
				resultStrings(v.Field(i), path+"."+f.Name, ex, fn)
			}
		}
	}
}

// Every text a Result carries is masked, and only the ids and codes tagged
// mask:"-" are not: a string field added to Result, or to a type inside it,
// is found here without a line in the test.
func TestMaskResultMasksEveryText(t *testing.T) {
	r := &Result{}
	growResult(reflect.ValueOf(r).Elem(), map[reflect.Type]int{})
	resultStrings(reflect.ValueOf(r).Elem(), "Result", "", func(_ string, s reflect.Value, _ string) { s.SetString("a " + jobToken + " b") })
	maskResult(masksOf(map[string]string{"API Token": jobToken}), r)
	var leaked, kept []string
	resultStrings(reflect.ValueOf(r).Elem(), "Result", "", func(path string, s reflect.Value, exempt string) {
		switch {
		case exempt != "" && s.String() == "a "+jobToken+" b":
			kept = append(kept, exempt)
		case s.String() != "a 🔒API Token b":
			leaked = append(leaked, path+" = "+s.String())
		}
	})
	if len(leaked) > 0 {
		t.Errorf("not masked:\n%s", strings.Join(leaked, "\n"))
	}
	// The ids and codes the agent hands back as they are, and the screen,
	// which is masked where it is read.
	want := []string{"ApprovalID", "Decision", "Device", "Rule", "Screen", "Settle", "Task"}
	slices.Sort(kept)
	if got := slices.Compact(kept); !slices.Equal(got, want) {
		t.Errorf("fields left unmasked: %v, want %v; tag mask:\"-\" only for those", got, want)
	}
}

// Masking a result changes no memory it was given: the apps and the scan of
// a result can be the gateway's own.
func TestMaskResultCopiesWhatItChanges(t *testing.T) {
	shared := []driver.App{{ID: "app", Name: "Name " + jobToken}}
	scan := &ScanView{Continuation: jobToken}
	r := &Result{Log: "log " + jobToken, Apps: shared, Scan: scan}
	maskResult(masksOf(map[string]string{"API Token": jobToken}), r)
	if r.Log != "log 🔒API Token" || r.Apps[0].Name != "Name 🔒API Token" || r.Scan.Continuation != "🔒API Token" {
		t.Errorf("result %+v", r)
	}
	if shared[0].Name != "Name "+jobToken || scan.Continuation != jobToken {
		t.Errorf("the given memory changed: %+v, %+v", shared, scan)
	}
}
