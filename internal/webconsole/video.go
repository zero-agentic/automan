package webconsole

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"golang.org/x/net/websocket"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// One WebSocket carries the video of every phone a page shows: the tiles
// in view and the phone open in the drawer or the big view. The page says
// which (watch) and which one it may use (focus); the server opens a
// stream for each that is live and closes the others. An iPhone's tile is
// live only as gateway.TileLive says, else the page keeps the last
// picture it decoded; the focused phone is always live. Each stream gets
// a number of its own, n: the page drops what comes for a number it
// closed. Text messages are JSON (videoMsg); binary ones a picture:
// n (two bytes, big-endian), then frameMessage.

const (
	videoPath     = "/api/video"
	maxSockets    = 16
	maxWatch      = 64
	writeTimeout  = 10 * time.Second
	idleTimeout   = 90 * time.Second
	maxLag        = 1500 * time.Millisecond
	reconcileTick = 5 * time.Second
)

// clientMsg is a message from the page.
type clientMsg struct {
	Type  string   `json:"type"` // "watch", "keyframe", "touch", "key", "ping"
	IDs   []string `json:"ids,omitempty"`
	Focus string   `json:"focus,omitempty"`
	N     uint16   `json:"n,omitempty"`
	A     string   `json:"a,omitempty"`
	X     float64  `json:"x,omitempty"`
	Y     float64  `json:"y,omitempty"`
	Turn  int      `json:"turn,omitempty"`
	Key   string   `json:"key,omitempty"`
}

// videoMsg is a message to the page.
type videoMsg struct {
	Type        string `json:"type"` // "open", "config", "ended", "error", "still", "busy"
	N           uint16 `json:"n,omitempty"`
	ID          string `json:"id,omitempty"`
	Codec       string `json:"codec,omitempty"`
	Description string `json:"description,omitempty"` // base64
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

func (s *Server) serveVideo(w http.ResponseWriter, r *http.Request) {
	if s.sockets.Add(1) > maxSockets {
		s.sockets.Add(-1)
		writeError(w, http.StatusServiceUnavailable, "too_many")
		return
	}
	defer s.sockets.Add(-1)
	v := who(r)
	ws := websocket.Server{
		Handshake: func(cfg *websocket.Config, r *http.Request) error {
			if r.Header.Get("Origin") != origin(r) {
				return errors.New("cross-origin WebSocket")
			}
			o, err := url.Parse(origin(r))
			if err != nil {
				return err
			}
			cfg.Origin = o
			return nil
		},
		Handler: func(c *websocket.Conn) { s.watch(r.Context(), c, v) },
	}
	ws.ServeHTTP(w, r)
}

// watcher is one page's WebSocket.
type watcher struct {
	s   *Server
	ws  *websocket.Conn
	v   visitor
	ctx context.Context

	wmu sync.Mutex // writes

	mu      sync.Mutex
	ids     []string
	focus   string
	streams map[string]*tileStream
	ended   map[string]time.Time // a stream that ended by itself, when
	next    uint16
	input   *session
}

// tileStream is one phone's open stream.
type tileStream struct {
	n         uint16
	cancel    context.CancelFunc
	keyFrames chan struct{}
	size      [2]int
}

// restartAfter is how long a phone whose stream ended waits before it
// opens again, unless it changes meanwhile.
const restartAfter = 5 * time.Second

func (s *Server) watch(ctx context.Context, ws *websocket.Conn, v visitor) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-ctx.Done()
		ws.Close()
	}()
	ws.MaxPayloadBytes = 16 << 10
	w := &watcher{s: s, ws: ws, v: v, ctx: ctx, streams: map[string]*tileStream{}, ended: map[string]time.Time{}}
	defer w.closeAll()
	changes := make(chan struct{}, 1)
	go w.follow(ctx, changes)
	go func() {
		defer cancel()
		for {
			var m clientMsg
			ws.SetReadDeadline(time.Now().Add(idleTimeout))
			if err := websocket.JSON.Receive(ws, &m); err != nil {
				return
			}
			w.take(m)
			if m.Type == "watch" {
				select {
				case changes <- struct{}{}:
				default:
				}
			}
		}
	}()
	t := time.NewTicker(reconcileTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
		case <-t.C:
		}
		w.reconcile()
	}
}

// follow wakes reconcile when the phones, tasks or needs change.
func (w *watcher) follow(ctx context.Context, changes chan<- struct{}) {
	for range w.s.opt.Fleet.Subscribe(ctx) {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
}

// take handles a message from the page.
func (w *watcher) take(m clientMsg) {
	switch m.Type {
	case "watch":
		ids := m.IDs
		if len(ids) > maxWatch {
			ids = ids[:maxWatch]
		}
		w.mu.Lock()
		w.ids = slices.Clone(ids)
		if m.Focus != w.focus {
			if w.input != nil {
				w.input.close()
				w.input = nil
			}
			w.focus = m.Focus
		}
		w.mu.Unlock()
	case "keyframe":
		w.mu.Lock()
		for _, st := range w.streams {
			if st.n == m.N {
				select {
				case st.keyFrames <- struct{}{}:
				default:
				}
			}
		}
		w.mu.Unlock()
	case "touch", "key":
		ss := w.session()
		if ss == nil {
			return
		}
		if (m.Type == "key" || m.A == string(driver.TouchDown)) && w.s.busy(w.v) != nil {
			w.send(videoMsg{Type: "busy"})
			return
		}
		if m.Type == "key" {
			ss.key(m.Key)
		} else {
			ss.touch(driver.TouchAction(m.A), m.X, m.Y, m.Turn)
		}
	}
}

// session returns the input session of the focused phone, once its
// stream's picture size is known.
func (w *watcher) session() *session {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.focus == "" {
		return nil
	}
	if w.input == nil {
		w.input = newSession(w.s, w.focus)
		if st := w.streams[w.focus]; st != nil && st.size[0] > 0 {
			w.input.setSize(st.size[0], st.size[1])
		}
	}
	return w.input
}

// reconcile opens the streams the page should get and closes the others.
func (w *watcher) reconcile() {
	f := w.s.opt.Fleet
	devices := f.Devices()
	tasks := f.Tasks()
	needs := f.Needs()
	w.mu.Lock()
	defer w.mu.Unlock()
	want := map[string]bool{}
	for _, id := range w.ids {
		i := slices.IndexFunc(devices, func(d gateway.DeviceView) bool { return d.Info.ID == id })
		if i < 0 || devices[i].Info.State != driver.StateOnline {
			continue
		}
		d := devices[i]
		live := id == w.focus
		if !live {
			keep := w.s.opt.LiveIdle != nil && w.s.opt.LiveIdle(id)
			live = gateway.TileLive(d, taskOf(d, tasks), needs, keep)
		}
		want[id] = live
	}
	for id, st := range w.streams {
		if !want[id] {
			st.cancel()
			delete(w.streams, id)
			msg := "ended"
			if _, shown := want[id]; shown {
				msg = "still"
			}
			go w.send(videoMsg{Type: msg, N: st.n, ID: id})
		}
	}
	for id, live := range want {
		if !live || w.streams[id] != nil {
			continue
		}
		if at, ok := w.ended[id]; ok && time.Since(at) < restartAfter {
			continue
		}
		w.next++
		ctx, cancel := context.WithCancel(w.ctx)
		st := &tileStream{n: w.next, cancel: cancel, keyFrames: make(chan struct{}, 1)}
		w.streams[id] = st
		go w.pump(ctx, id, st)
	}
}

func (w *watcher) closeAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, st := range w.streams {
		st.cancel()
	}
	if w.input != nil {
		w.input.close()
	}
}

// pump passes one phone's stream to the page until ctx ends or the
// stream does.
func (w *watcher) pump(ctx context.Context, id string, ts *tileStream) {
	defer func() {
		w.mu.Lock()
		if w.streams[id] == ts {
			delete(w.streams, id)
			w.ended[id] = time.Now()
		}
		w.mu.Unlock()
	}()
	if w.send(videoMsg{Type: "open", N: ts.n, ID: id}) != nil {
		return
	}
	st, err := w.s.opt.Fleet.Stream(ctx, id, driver.StreamOptions{})
	if err != nil {
		if ctx.Err() == nil {
			w.send(videoMsg{Type: "error", N: ts.n, ID: id, Detail: err.Error()})
		}
		return
	}
	defer st.Close()
	conv := &converter{codec: st.Codec()}
	needKey := true
	var lag lagMeter
	for {
		select {
		case <-ctx.Done():
			return
		case <-ts.keyFrames:
			needKey = true
			requestKeyFrame(st)
		case p, ok := <-st.Packets():
			if !ok {
				w.send(videoMsg{Type: "ended", N: ts.n, ID: id})
				return
			}
			cfg, chunk, err := conv.convert(p)
			if err != nil {
				if !errors.Is(err, errNoConfig) {
					w.s.log.Warn("web console: cannot pass a picture on", "device", id, "err", err)
				}
				continue
			}
			if cfg != nil {
				w.mu.Lock()
				ts.size = [2]int{cfg.Width, cfg.Height}
				if w.input != nil && w.focus == id {
					w.input.setSize(cfg.Width, cfg.Height)
				}
				w.mu.Unlock()
				if w.send(videoMsg{Type: "config", N: ts.n, ID: id, Codec: cfg.Codec, Width: cfg.Width, Height: cfg.Height,
					Description: base64.StdEncoding.EncodeToString(cfg.Description)}) != nil {
					return
				}
				needKey = true
			}
			if chunk == nil {
				continue
			}
			behind := lag.behind(p.PTS, time.Now()) > maxLag
			if needKey || behind {
				if !p.KeyFrame || behind {
					if !needKey {
						requestKeyFrame(st)
					}
					needKey = true
					continue
				}
				needKey = false
			}
			if w.write(frameMessage(ts.n, p, chunk)) != nil {
				return
			}
		}
	}
}

func (w *watcher) send(m videoMsg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	w.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	return websocket.Message.Send(w.ws, string(b))
}

func (w *watcher) write(b []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	w.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	return websocket.Message.Send(w.ws, b)
}

// lagMeter tells how far behind the phone the pictures sent are: the
// time since the first picture, less its presentation time, above the
// least such difference seen (the network's and the phone's usual delay).
type lagMeter struct {
	base time.Time
	min  time.Duration
	set  bool
}

func (l *lagMeter) behind(pts time.Duration, now time.Time) time.Duration {
	if !l.set {
		l.base, l.set = now, true
		l.min = now.Sub(l.base) - pts
		return 0
	}
	d := now.Sub(l.base) - pts
	if d < l.min {
		l.min = d
	}
	return d - l.min
}

func requestKeyFrame(st driver.Stream) {
	if kr, ok := st.(interface{ RequestKeyFrame() }); ok {
		kr.RequestKeyFrame()
	}
}
