package webconsole

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/tailnet"
)

type fakeStream struct {
	ch     chan driver.Packet
	closed chan struct{}
	once   sync.Once
}

func newFakeStream() *fakeStream {
	return &fakeStream{ch: make(chan driver.Packet, 16), closed: make(chan struct{})}
}

func (f *fakeStream) Codec() driver.Codec           { return driver.H264 }
func (f *fakeStream) Size() (int, int)              { return 640, 360 }
func (f *fakeStream) Packets() <-chan driver.Packet { return f.ch }
func (f *fakeStream) Err() error                    { return nil }
func (f *fakeStream) Close() error                  { f.once.Do(func() { close(f.closed) }); return nil }

// fakeFleet has phones that stream and take input; the rest of Fleet is
// not used.
type fakeFleet struct {
	Fleet
	mu      sync.Mutex
	devices []gateway.DeviceView
	streams map[string]*fakeStream
	opened  chan string
	input   chan string
	away    map[string]string
}

func newFakeFleet(devices ...gateway.DeviceView) *fakeFleet {
	return &fakeFleet{devices: devices, streams: map[string]*fakeStream{}, opened: make(chan string, 16), input: make(chan string, 64)}
}

func (f *fakeFleet) Devices() []gateway.DeviceView {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]gateway.DeviceView(nil), f.devices...)
}
func (f *fakeFleet) Tasks() []gateway.TaskView { return nil }
func (f *fakeFleet) Needs() []gateway.NeedView { return nil }
func (f *fakeFleet) Subscribe(ctx context.Context) <-chan gateway.Event {
	ch := make(chan gateway.Event)
	go func() { <-ctx.Done(); close(ch) }()
	return ch
}
func (f *fakeFleet) Stream(ctx context.Context, id string, _ driver.StreamOptions) (driver.Stream, error) {
	st := newFakeStream()
	f.mu.Lock()
	f.streams[id] = st
	f.mu.Unlock()
	f.opened <- id
	return st, nil
}
func (f *fakeFleet) stream(id string) *fakeStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.streams[id]
}
func (f *fakeFleet) Touch(id string, a driver.TouchAction, p screen.Point) error {
	f.input <- fmt.Sprintf("%s %s %d,%d", id, a, p.X, p.Y)
	return nil
}
func (f *fakeFleet) Key(id string, k driver.Key) error {
	f.input <- fmt.Sprintf("%s key %s", id, k)
	return nil
}
func (f *fakeFleet) Away(_ context.Context, id string) (driver.Away, error) {
	if a, ok := f.away[id]; ok {
		return driver.Away{On: true, Addr: a}, nil
	}
	return driver.Away{}, errors.New("not away")
}

func online(id string, p driver.Platform, st gateway.DeviceStatus) gateway.DeviceView {
	return gateway.DeviceView{Info: driver.Info{ID: id, Name: id, Platform: p, State: driver.StateOnline}, Status: st}
}

// keyFrame is a packet with an SPS, a PPS and an IDR slice: a
// configuration and a key frame.
func keyFrame(t *testing.T) driver.Packet {
	return driver.Packet{Data: annexB(unhex(t, h264SPSHex), unhex(t, h264PPSHex), []byte{0x65, 0x88, 0x84, 0x00}), KeyFrame: true}
}

// videoConn serves the console to the owner's phone and dials its
// video WebSocket from there.
func videoConn(t *testing.T, f *fakeFleet, from string) *websocket.Conn {
	t.Helper()
	return videoConnStatus(t, f, from, testStatus())
}

func videoConnStatus(t *testing.T, f *fakeFleet, from string, st tailnet.Status) *websocket.Conn {
	t.Helper()
	s := New(Options{Fleet: f, Tailnet: func(context.Context) (tailnet.Status, error) { return st, nil }})
	s.who.local = func(netip.Addr, tailnet.Device) bool { return false }
	name := host
	s.host.Store(&name)
	hs := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = from + ":51234"
		r.Host = host + ":" + Port
		s.handler.ServeHTTP(w, at(r, self))
	}))
	t.Cleanup(hs.Close)
	cfg, err := websocket.NewConfig(strings.Replace(hs.URL, "https", "wss", 1)+videoPath, "https://"+host+":"+Port)
	if err != nil {
		t.Fatal(err)
	}
	cfg.TlsConfig = &tls.Config{InsecureSkipVerify: true}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	return ws
}

func sendMsg(t *testing.T, ws *websocket.Conn, m clientMsg) {
	t.Helper()
	if err := websocket.JSON.Send(ws, m); err != nil {
		t.Fatal(err)
	}
}

// next returns the next text message of type typ, skipping pictures and
// other messages.
func next(t *testing.T, ws *websocket.Conn, typ string) videoMsg {
	t.Helper()
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var b []byte
		if err := websocket.Message.Receive(ws, &b); err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		var m videoMsg
		if json.Unmarshal(b, &m) == nil && m.Type == typ {
			return m
		}
	}
}

func waitOpened(t *testing.T, f *fakeFleet, want string) {
	t.Helper()
	select {
	case id := <-f.opened:
		if id != want {
			t.Fatalf("opened %s, want %s", id, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s's stream did not open", want)
	}
}

// Watching opens a stream per live phone and passes its pictures with the
// stream's number; a phone no longer watched has its stream closed; an
// idle iPhone opens only once it is focused.
func TestVideoWatch(t *testing.T) {
	f := newFakeFleet(online("a1", driver.Android, gateway.DeviceIdle), online("i1", driver.IOS, gateway.DeviceIdle))
	ws := videoConn(t, f, "100.64.0.2")
	sendMsg(t, ws, clientMsg{Type: "watch", IDs: []string{"a1", "i1"}})
	waitOpened(t, f, "a1")
	open := next(t, ws, "open")
	f.stream("a1").ch <- keyFrame(t)
	cfg := next(t, ws, "config")
	if cfg.N != open.N || cfg.ID != "a1" || !strings.HasPrefix(cfg.Codec, "avc1.") {
		t.Fatalf("config %+v after open %+v", cfg, open)
	}
	var pic []byte
	if err := websocket.Message.Receive(ws, &pic); err != nil {
		t.Fatal(err)
	}
	if n := binary.BigEndian.Uint16(pic); n != open.N {
		t.Fatalf("picture of stream %d, want %d", n, open.N)
	}
	select {
	case id := <-f.opened:
		t.Fatalf("%s opened, an idle iPhone's tile is not live", id)
	case <-time.After(100 * time.Millisecond):
	}

	sendMsg(t, ws, clientMsg{Type: "watch", IDs: []string{"i1"}, Focus: "i1"})
	waitOpened(t, f, "i1")
	select {
	case <-f.stream("a1").closed:
	case <-time.After(5 * time.Second):
		t.Fatal("a1's stream stayed open")
	}
}

// Touches and keys go to the focused phone only, mapped to its picture.
func TestVideoInput(t *testing.T) {
	f := newFakeFleet(online("a1", driver.Android, gateway.DeviceIdle), online("a2", driver.Android, gateway.DeviceIdle))
	ws := videoConn(t, f, "100.64.0.2")
	sendMsg(t, ws, clientMsg{Type: "watch", IDs: []string{"a1", "a2"}, Focus: "a2"})
	for range 2 {
		<-f.opened
	}
	for _, id := range []string{"a1", "a2"} {
		f.stream(id).ch <- keyFrame(t)
	}
	next(t, ws, "config")
	next(t, ws, "config")
	sendMsg(t, ws, clientMsg{Type: "touch", A: "down", X: 0.5, Y: 0.5})
	sendMsg(t, ws, clientMsg{Type: "touch", A: "up", X: 0.5, Y: 0.5})
	sendMsg(t, ws, clientMsg{Type: "key", Key: "home"})
	for _, want := range []string{"a2 down 320,180", "a2 up 320,180", "a2 key home"} {
		select {
		case got := <-f.input:
			if got != want {
				t.Fatalf("input %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q", want)
		}
	}
}

// A phone an agent works on, opening the console in its own browser, may
// not touch.
func TestVideoBusy(t *testing.T) {
	busy := online("a1", driver.Android, gateway.DeviceWorking)
	busy.TaskID = "t1"
	f := newFakeFleet(busy)
	f.away = map[string]string{"a1": "100.64.0.2"}
	st := testStatus()
	st.Peers[0].OS = "android"
	ws := videoConnStatus(t, f, "100.64.0.2", st)
	sendMsg(t, ws, clientMsg{Type: "watch", IDs: []string{"a1"}, Focus: "a1"})
	<-f.opened
	f.stream("a1").ch <- keyFrame(t)
	next(t, ws, "config")
	sendMsg(t, ws, clientMsg{Type: "touch", A: "down", X: 0.5, Y: 0.5})
	next(t, ws, "busy")
	select {
	case got := <-f.input:
		t.Fatalf("busy phone's input passed: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
}

// A phone an agent uses whose tailnet address Automan cannot read may be
// the visitor's; one that cannot be on the tailnet is not.
func TestBusyUnknownAddress(t *testing.T) {
	working := online("a1", driver.Android, gateway.DeviceWorking)
	working.TaskID = "t1"
	v := visitor{Via: viaTailnet, Device: tailnet.Device{OS: "android", Addrs: []netip.Addr{netip.MustParseAddr("100.64.0.2")}}}

	f := newFakeFleet(working)
	s := New(Options{Fleet: f})
	if s.busy(v) == nil {
		t.Fatal("unreadable address: not busy")
	}
	u := &unsupportedFleet{newFakeFleet(working)}
	if s := New(Options{Fleet: u}); s.busy(v) != nil {
		t.Fatal("a phone off the tailnet is busy for everyone")
	}
	f.away = map[string]string{"a1": "100.64.0.9"}
	if s := New(Options{Fleet: f}); s.busy(v) != nil {
		t.Fatal("another phone's agent makes this one busy")
	}
}

// On the local network, a phone Automan reaches over Wi-Fi is known by
// its adb serial's address.
func TestBusyOnLAN(t *testing.T) {
	working := online("192.168.1.30:5555", driver.Android, gateway.DeviceWorking)
	working.TaskID = "t1"
	s := New(Options{Fleet: newFakeFleet(working)})
	lan := func(a string) visitor {
		return visitor{Via: viaLAN, Device: tailnet.Device{Addrs: []netip.Addr{netip.MustParseAddr(a)}}}
	}
	if s.busy(lan("192.168.1.30")) == nil {
		t.Fatal("the working phone's own address: not busy")
	}
	if s.busy(lan("192.168.1.31")) != nil {
		t.Fatal("another device on the network is busy")
	}
	if s.busy(visitor{Via: viaLocal}) != nil {
		t.Fatal("this computer is busy")
	}
}

type unsupportedFleet struct{ *fakeFleet }

func (unsupportedFleet) Away(context.Context, string) (driver.Away, error) {
	return driver.Away{}, fmt.Errorf("demo: %w", driver.ErrUnsupported)
}
