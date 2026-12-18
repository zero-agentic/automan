package webconsole

import (
	"net/http"
	"sync"
	"time"
)

// What changed, as the pages hear of it on /api/events: a page that hears
// one reads that part again.
const (
	evPhones = "phones"
	evTasks  = "tasks"
	evNeeds  = "needs"
	// evJobs: the runner's tasks or conversations changed, which may
	// change what the phones and Needs you show too.
	evJobs  = "jobs"
	evChats = "chats"
	// evStream: an answer of the assistant streams.
	evStream = "stream"
	// evSchedules: the schedules changed.
	evSchedules = "schedules"
)

// RunnerChanged tells the pages that the runner's tasks or conversations
// changed (operator.Options.Notify).
func (s *Server) RunnerChanged() {
	s.events.publish(evJobs)
	s.events.publish(evChats)
}

// Streamed tells the pages that an answer streams
// (operator.Options.Streamed).
func (s *Server) Streamed() { s.events.publish(evStream) }

// SchedulesChanged tells the pages that the schedules changed.
func (s *Server) SchedulesChanged() { s.events.publish(evSchedules) }

// Event stream timing.
const (
	// eventsGather is how long a page's events gather before they are
	// sent, each kind once.
	eventsGather = 100 * time.Millisecond
	// eventsPing keeps the stream open through proxies and sleeping
	// radios.
	eventsPing = 25 * time.Second
)

// hub passes events to every page's stream.
type hub struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func newHub() *hub { return &hub{subs: map[chan string]struct{}{}} }

func (h *hub) subscribe() chan string {
	ch := make(chan string, 16)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *hub) unsubscribe(ch chan string) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// publish tells every page that kind changed. A page too slow to take it
// already has events waiting, and reads everything again then anyway.
func (h *hub) publish(kind string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- kind:
		default:
		}
	}
}

// serveEvents streams events to a page (Server-Sent Events) until it goes
// or the console stops.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(": hello\n\n")); err != nil || rc.Flush() != nil {
		return
	}
	ch := s.events.subscribe()
	defer s.events.unsubscribe(ch)
	ping := time.NewTicker(eventsPing)
	defer ping.Stop()
	var gather <-chan time.Time
	pending := map[string]bool{}
	for {
		var out []byte
		select {
		case <-r.Context().Done():
			return
		case kind := <-ch:
			pending[kind] = true
			if gather == nil {
				gather = time.After(eventsGather)
			}
			continue
		case <-gather:
			gather = nil
			for kind := range pending {
				out = append(out, "event: "+kind+"\ndata: 1\n\n"...)
			}
			clear(pending)
		case <-ping.C:
			out = []byte(": ping\n\n")
		}
		if _, err := w.Write(out); err != nil || rc.Flush() != nil {
			return
		}
	}
}
