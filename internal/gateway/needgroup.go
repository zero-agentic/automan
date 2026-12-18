package gateway

import (
	"cmp"
	"time"

	"github.com/zero-agentic/automan/internal/policy"
)

// NeedGroup is requests that one card answers: approvals with the same
// task, rule, tool and title (NeedView.Merge), handoffs with the same task
// and words, or a request on its own.
type NeedGroup struct {
	Key   string
	Needs []NeedView
	// PerPhone is set when the requests are answered phone by phone, never
	// with Allow all: one is a payment or one of Automan's own asks that the
	// mode does not lift (D7).
	PerPhone bool
	// Deadline is the first of the requests' deadlines, zero when none has.
	Deadline time.Time
}

// GroupNeeds groups needs by their Merge key, and a task's handoffs by what
// they ask, in the order the first of each came; any other need is a group
// of its own. mode is the task's.
func GroupNeeds(needs []NeedView, mode policy.Mode) []NeedGroup {
	var out []NeedGroup
	at := map[string]int{}
	for _, n := range needs {
		key := n.Merge
		if n.Kind == NeedHandoff && n.Job != "" {
			key = "handoff\x00" + n.Job + "\x00" + n.Title
		}
		i, ok := at[key]
		if !ok || key == "" {
			i = len(out)
			out = append(out, NeedGroup{Key: cmp.Or(key, n.ID)})
			if key != "" {
				at[key] = i
			}
		}
		g := &out[i]
		g.Needs = append(g.Needs, n)
		g.PerPhone = g.PerPhone || perPhone(n, mode)
		if !n.Deadline.IsZero() && (g.Deadline.IsZero() || n.Deadline.Before(g.Deadline)) {
			g.Deadline = n.Deadline
		}
	}
	return out
}

// perPhone reports whether a request is a payment or one of Automan's own
// asks that mode does not lift.
func perPhone(n NeedView, mode policy.Mode) bool {
	for _, c := range n.Classes {
		if (c == policy.AskPayment || c == policy.AskFixed) && !mode.Lifts(c) {
			return true
		}
	}
	return false
}
