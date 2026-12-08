package operator

import "slices"

// A phone runs one of the Runner's tasks at a time, and may be in any number
// of jobs. Who has it is its claim: the conversation that runs on it, or a
// job while one of its rows starts. Who wants it while it is claimed waits in
// its queue, in the order they asked: the jobs' rows (wantLocked) behind the
// asks that go first (a schedule's, a planner's task), so that a phone
// alternates between jobs row by row and a single task never loses to the
// next row.

// phoneClaim is who has a phone and who waits for it.
type phoneClaim struct {
	holder string
	queue  []waiter
}

type waiter struct {
	who   string
	front bool
}

func (c *phoneClaim) index(who string) int {
	return slices.IndexFunc(c.queue, func(w waiter) bool { return w.who == who })
}

// fronts is how many waiters go before the jobs' rows.
func (c *phoneClaim) fronts() int {
	n := 0
	for _, w := range c.queue {
		if w.front {
			n++
		}
	}
	return n
}

func (c *phoneClaim) drop(who string) bool {
	if i := c.index(who); i >= 0 {
		c.queue = slices.Delete(c.queue, i, i+1)
		return true
	}
	return false
}

// claimOfLocked is the phone's claim, made when it has none. The caller
// holds r.mu.
func (r *Runner) claimOfLocked(device string) *phoneClaim {
	c := r.claims[device]
	if c == nil {
		c = &phoneClaim{}
		r.claims[device] = c
	}
	return c
}

// freeForLocked reports whether who may take the phone now: nobody has it
// and nobody waits ahead of who. The caller holds r.mu.
func (r *Runner) freeForLocked(device, who string, front bool) bool {
	c := r.claims[device]
	if c == nil {
		return r.active[device] == ""
	}
	if who != "" && c.holder == who {
		return true
	}
	if c.holder != "" || r.active[device] != "" {
		return false
	}
	ahead := c.index(who)
	if ahead < 0 {
		ahead = len(c.queue)
		if front {
			ahead = c.fronts()
		}
	}
	return ahead == 0
}

// claimLocked gives the phone to who when it is free for them; otherwise who
// waits in its queue, ahead of the jobs' rows when front. The caller holds
// r.mu.
func (r *Runner) claimLocked(device, who string, front bool) bool {
	c := r.claimOfLocked(device)
	if r.freeForLocked(device, who, front) {
		c.drop(who)
		c.holder = who
		return true
	}
	if c.holder != who && c.index(who) < 0 {
		w := waiter{who, front}
		if front {
			c.queue = slices.Insert(c.queue, c.fronts(), w)
		} else {
			c.queue = append(c.queue, w)
		}
	}
	return false
}

// takeLocked gives the phone to a conversation that starts: the one who
// claimed it for it (a job's row, a planner's task) hands it on, and any
// other task takes it when nobody has it, ahead of whoever waits, leaving
// the queue if it waited there (from). The caller holds r.mu.
func (r *Runner) takeLocked(device, from, id string) bool {
	c := r.claimOfLocked(device)
	switch {
	case from != "" && c.holder == from:
	case c.holder == "" && r.active[device] == "":
		c.drop(from)
	default:
		return false
	}
	c.holder = id
	return true
}

// releaseLocked lets go of who's claim on the phone, or its place in the
// queue; it reports whether the phone became free. The caller holds r.mu
// and pokes the jobs after (pokeJobs).
func (r *Runner) releaseLocked(device, who string) bool {
	c := r.claims[device]
	if c == nil {
		return false
	}
	freed := false
	if c.holder == who {
		c.holder, freed = "", true
	}
	c.drop(who)
	if c.holder == "" && len(c.queue) == 0 {
		delete(r.claims, device)
	}
	return freed
}

// wantLocked makes who, a job, wait for exactly the phones in devices, in
// the order of each queue, and for no other. The caller holds r.mu.
func (r *Runner) wantLocked(who string, devices []string) {
	for d, c := range r.claims {
		if !slices.Contains(devices, d) && c.drop(who) && c.holder == "" && len(c.queue) == 0 {
			delete(r.claims, d)
		}
	}
	for _, d := range devices {
		c := r.claimOfLocked(d)
		if c.holder != who && c.index(who) < 0 {
			c.queue = append(c.queue, waiter{who: who})
		}
	}
}

// release lets go of who's claim on the phone and wakes the jobs.
func (r *Runner) release(device, who string) {
	r.mu.Lock()
	freed := r.releaseLocked(device, who)
	r.mu.Unlock()
	if freed {
		r.pokeJobs()
	}
}

// pokeJobs wakes every job, for a phone that became free.
func (r *Runner) pokeJobs() {
	for _, jr := range r.allJobs() {
		jr.poke()
	}
}

// AskPhone puts who, a schedule's run, in the phone's queue ahead of the
// jobs' rows, and reports whether the phone is free for it now: then the
// run starts (StartScheduled with Scheduled.Claim set to who). A run that
// gives up calls UnaskPhone.
func (r *Runner) AskPhone(device, who string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.claimOfLocked(device)
	if c.index(who) < 0 {
		c.queue = slices.Insert(c.queue, c.fronts(), waiter{who, true})
	}
	return c.holder == "" && r.active[device] == "" && c.queue[0].who == who
}

// UnaskPhone takes who out of the phone's queue.
func (r *Runner) UnaskPhone(device, who string) { r.release(device, who) }

// Queued is how many wait for the phone: rows of jobs, a schedule, a
// planner's task.
func (r *Runner) Queued(device string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.claims[device]; c != nil {
		return len(c.queue)
	}
	return 0
}
