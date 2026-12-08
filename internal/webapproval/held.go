package webapproval

import (
	"bytes"
	"cmp"
	"image"
	"image/jpeg"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
)

// Held rows (docs/notes/fleet-tasks.md, D5): a row of a task nobody
// watches that asked the person and got no answer is held, off its phone,
// until its own time (Until), not the approval's 60 seconds. The page lists
// them next to the approvals and answers them the same way: a fresh
// challenge for the row and the decision, signed by the passkey with the
// person verified, and the first answer wins. Nothing of them is kept here.

// HeldRow is a held row as the page shows it. Name is the row's name,
// never a secret column's value.
type HeldRow struct {
	Job      string
	Row      int
	Task     string // the task's title
	Name     string
	Phone    string // the name of the phone it was held on
	Rule     string
	App      string
	Title    string
	Until    time.Time
	ShotSize image.Point // the screen as it asked; zero when there is none
}

// Held is the held rows of Automan's tasks, as far as the page reaches
// them.
type Held interface {
	HeldRows() []HeldRow
	// HeldShot is the screen as the row asked; nil when there is none.
	HeldShot(job string, row int) image.Image
	// AnswerHeld lets the row run again with what it asked for, or ends it
	// failed; it refuses a row that is no longer held or past its Until.
	AnswerHeld(job string, row int, allow bool) error
}

// SetHeld gives the page the held rows to list and answer; nil lists none.
func (s *Server) SetHeld(h Held) {
	s.mu.Lock()
	s.held = h
	s.mu.Unlock()
}

func (s *Server) heldRows() Held {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held
}

const heldPrefix = "held:"

func heldID(job string, row int) string { return heldPrefix + job + ":" + strconv.Itoa(row) }

// parseHeld reads a card's id that names a held row.
func parseHeld(id string) (job string, row int, ok bool) {
	rest, ok := strings.CutPrefix(id, heldPrefix)
	if !ok {
		return "", 0, false
	}
	i := strings.LastIndexByte(rest, ':')
	if i <= 0 {
		return "", 0, false
	}
	row, err := strconv.Atoi(rest[i+1:])
	return rest[:i], row, err == nil
}

// heldRow is the held row a card names, while it is held and its time is
// not up.
func (s *Server) heldRow(id string) (HeldRow, bool) {
	job, row, ok := parseHeld(id)
	h := s.heldRows()
	if !ok || h == nil {
		return HeldRow{}, false
	}
	now := time.Now()
	for _, r := range h.HeldRows() {
		if r.Job == job && r.Row == row && now.Before(r.Until) {
			return r, true
		}
	}
	return HeldRow{}, false
}

// heldViews are the cards of the held rows whose time is not up.
func (s *Server) heldViews() []needView {
	h := s.heldRows()
	if h == nil {
		return nil
	}
	now := time.Now()
	var out []needView
	for _, r := range h.HeldRows() {
		if !now.Before(r.Until) {
			continue
		}
		v := needView{ID: heldID(r.Job, r.Row), Task: r.Task, Row: r.Name, Phone: r.Phone, Title: cmp.Or(r.Title, r.Rule),
			Rule: r.Rule, App: r.App, Deadline: r.Until.UnixMilli(), Answerable: true, Held: true}
		if r.ShotSize.X > 0 && r.ShotSize.Y > 0 {
			v.Shot = &shotView{W: r.ShotSize.X, H: r.ShotSize.Y}
		}
		out = append(out, v)
	}
	return out
}

// heldShot sends a held row's screen, as JPEG.
func (s *Server) heldShot(w http.ResponseWriter, id string) {
	job, row, _ := parseHeld(id)
	if _, ok := s.heldRow(id); !ok {
		apiError(w, http.StatusNotFound, "gone")
		return
	}
	img := s.heldRows().HeldShot(job, row)
	if img == nil {
		apiError(w, http.StatusNotFound, "gone")
		return
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		apiError(w, http.StatusInternalServerError, "shot")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(buf.Bytes())
}

// decideHeld gives a checked answer to the held row; the first answer
// wins, and one after the row's time counts for nothing.
func (s *Server) decideHeld(w http.ResponseWriter, c *challenge, p *phone) {
	r, ok := s.heldRow(c.need)
	if !ok {
		writeJSON(w, http.StatusOK, decideResp{Result: "gone", Late: !time.Now().Before(c.deadline)})
		return
	}
	if err := s.heldRows().AnswerHeld(r.Job, r.Row, c.decision == gateway.AllowOnce); err != nil {
		writeJSON(w, http.StatusOK, decideResp{Result: "gone", Late: !time.Now().Before(c.deadline)})
		return
	}
	s.log.Info("approvals in the browser: answered a held row", "job", r.Job, "row", r.Row, "decision", c.decision,
		"login", p.Login, "browser", p.Browser)
	writeJSON(w, http.StatusOK, decideResp{Result: "done"})
}
