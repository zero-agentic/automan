package webapproval

import (
	"fmt"
	"image"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
)

// fakeHeld is a task's held rows; an answer takes the row away, as the
// runner does.
type fakeHeld struct {
	mu      sync.Mutex
	rows    []HeldRow
	answers []string
}

func (f *fakeHeld) HeldRows() []HeldRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.rows)
}

func (f *fakeHeld) HeldShot(job string, row int) image.Image {
	return image.NewRGBA(image.Rect(0, 0, 90, 160))
}

func (f *fakeHeld) AnswerHeld(job string, row int, allow bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.rows, func(r HeldRow) bool { return r.Job == job && r.Row == row })
	if i < 0 || !time.Now().Before(f.rows[i].Until) {
		return fmt.Errorf("not held")
	}
	f.rows = slices.Delete(f.rows, i, i+1)
	f.answers = append(f.answers, fmt.Sprintf("%s/%d:%v", job, row, allow))
	return nil
}

func (f *fakeHeld) answered() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.answers)
}

func heldRow(row int, until time.Duration) HeldRow {
	return HeldRow{Job: "job1", Row: row, Task: "Store prices", Name: "Store 12", Phone: "Pixel 9", Rule: "Payments",
		App: "Shop", Title: "Pay $12.80?", Until: time.Now().Add(until), ShotSize: image.Pt(90, 160)}
}

// Held rows show next to the approvals with what the row asked and its
// own time, and Allow or Deny reach the runner only with the passkey's
// signature, made with the person verified. The first answer wins.
func TestHeldRows(t *testing.T) {
	for _, tc := range []struct {
		decision string
		want     string
	}{{"allow", "job1/2:true"}, {"deny", "job1/2:false"}} {
		t.Run(tc.decision, func(t *testing.T) {
			held := &fakeHeld{rows: []HeldRow{heldRow(2, 30*time.Minute), heldRow(3, -time.Second)}}
			h := newHarness(t, &fakeSource{noAnswer: true, needs: []gateway.NeedView{payment("ap_1")}})
			h.s.SetHeld(held)
			h.pair()
			var needs needsResp
			h.post("needs", nil, &needs)
			if len(needs.Needs) != 2 {
				t.Fatalf("needs %+v", needs.Needs)
			}
			n := needs.Needs[1]
			if !n.Held || !n.Answerable || n.ID != heldID("job1", 2) || n.Task != "Store prices" || n.Row != "Store 12" ||
				n.Phone != "Pixel 9" || n.Rule != "Payments" || n.App != "Shop" || n.Title != "Pay $12.80?" ||
				n.Deadline < time.Now().Add(29*time.Minute).UnixMilli() || n.Shot == nil || n.Shot.W != 90 {
				t.Fatalf("card %+v", n)
			}
			if c := h.shot(n.ID); c != 200 {
				t.Fatalf("shot: %d", c)
			}

			// Without the person verified, nothing.
			h.uv = false
			var e apiErr
			if c := h.post("decide", h.sign(h.challenge(n.ID, tc.decision)), &e); c != http.StatusForbidden || e.Error != "passkey" {
				t.Fatalf("decide without user verification: %d %+v", c, e)
			}
			h.uv = true
			if got := held.answered(); len(got) != 0 {
				t.Fatalf("answered %v", got)
			}

			ch := h.challenge(n.ID, tc.decision)
			var res decideResp
			if c := h.post("decide", h.sign(ch), &res); c != 200 || res.Result != "done" {
				t.Fatalf("decide: %d %+v", c, res)
			}
			if got := held.answered(); !slices.Equal(got, []string{tc.want}) {
				t.Fatalf("answered %v", got)
			}
			// Answered: gone for a second answer.
			if c := h.post("challenge", challengeReq{ID: n.ID, Decision: tc.decision}, &e); c != http.StatusNotFound || e.Error != "gone" {
				t.Fatalf("a second challenge: %d %+v", c, e)
			}
		})
	}
}

// A held row past its time is neither listed nor answered, even with a
// challenge taken before.
func TestHeldRowPastItsTime(t *testing.T) {
	held := &fakeHeld{rows: []HeldRow{heldRow(1, 300*time.Millisecond), heldRow(2, -time.Second)}}
	h := newHarness(t, &fakeSource{noAnswer: true})
	h.s.SetHeld(held)
	h.pair()
	var e apiErr
	if c := h.post("challenge", challengeReq{ID: heldID("job1", 2), Decision: "allow"}, &e); c != http.StatusNotFound || e.Error != "gone" {
		t.Fatalf("challenge past the time: %d %+v", c, e)
	}
	ch := h.challenge(heldID("job1", 1), "allow")
	if ch.Expires > time.Now().Add(time.Second).UnixMilli() {
		t.Fatalf("the challenge outlives the row: %+v", ch)
	}
	time.Sleep(400 * time.Millisecond)
	var needs needsResp
	if h.post("needs", nil, &needs); len(needs.Needs) != 0 {
		t.Fatalf("needs %+v", needs.Needs)
	}
	var res decideResp
	if c := h.post("decide", h.sign(ch), &res); c != 200 || res.Result != "gone" || !res.Late {
		t.Fatalf("decide: %d %+v", c, res)
	}
	if got := held.answered(); len(got) != 0 {
		t.Fatalf("answered %v", got)
	}
}
