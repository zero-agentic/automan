package harness

import (
	"slices"
	"time"
)

// The conversations the Runner holds in memory (Runner.runs): those that run,
// those agents handed Automan for a while after they ended (keepFor,
// keepEnded), and the last few the person ran or opened (keepOpen). Rows of
// batch jobs are held while they run; their jobs hold them after. An ended
// conversation that is let go is whole on disk, and Open reads it back.

// keepOpen is how many ended conversations of the person's the Runner holds.
const keepOpen = 8

// holdLocked holds ru, and lets go of what no longer needs holding. The
// caller holds r.mu.
func (r *Runner) holdLocked(ru *run) {
	ru.used = time.Now()
	r.runs[ru.st.ID] = ru
	r.trimLocked()
}

// trimLocked lets go of the ended conversations past the limits. The caller
// holds r.mu.
func (r *Runner) trimLocked() {
	var handed, person []*run
	rows := map[string][]*run{}
	for id, ru := range r.runs {
		s := ru.status()
		switch {
		case s.Running():
		case ru.req.job != nil:
			rows[s.Device] = append(rows[s.Device], ru)
		case ru.handed && time.Since(s.Ended) > keepFor:
			delete(r.runs, id)
		case ru.handed:
			handed = append(handed, ru)
		default:
			person = append(person, ru)
		}
	}
	drop := func(rs []*run, keep int) {
		if len(rs) <= keep {
			return
		}
		slices.SortFunc(rs, func(a, b *run) int { return b.used.Compare(a.used) })
		for _, ru := range rs[keep:] {
			delete(r.runs, ru.st.ID)
		}
	}
	drop(handed, keepEnded)
	drop(person, keepOpen)
	for device, rs := range rows {
		if _, busy := r.active[device]; busy {
			drop(rs, 0)
		} else {
			drop(rs, 1)
		}
	}
}
