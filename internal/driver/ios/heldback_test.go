package ios

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/screen"
)

func TestSilenceHoldsBackAStreamThatNeverGotAPacket(t *testing.T) {
	start := time.Now()
	after := start.Add(videoSilence + time.Second)
	dst := &net.UDPAddr{IP: net.ParseIP("fd00::1"), Port: 5000}
	newMedia := func() *media {
		return &media{started: start, dst: dst, ready: make(chan struct{}), done: make(chan struct{}), heldBack: make(chan struct{})}
	}

	m := newMedia()
	if err := m.silence(start.Add(time.Second)); err != nil || m.blind.Load() {
		t.Fatalf("within the silence allowed: err %v, blind %v", err, m.blind.Load())
	}
	if err := m.silence(after); err != nil || !m.blind.Load() {
		t.Fatalf("nothing ever came: err %v, blind %v", err, m.blind.Load())
	}
	if err := m.silence(after.Add(time.Minute)); err != nil {
		t.Fatalf("held back stays up: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := m.waitReady(ctx); !errors.Is(err, errVideoHeldBack) {
		t.Fatalf("waitReady = %v", err)
	}

	m = newMedia()
	m.datagrams.Add(1)
	m.lastRTCP.Store(start.UnixNano())
	if err := m.silence(after); err == nil || m.blind.Load() {
		t.Fatalf("packets came, then none: err %v, blind %v", err, m.blind.Load())
	}

	m = newMedia()
	m.dst = nil
	if err := m.silence(after); err == nil || m.blind.Load() {
		t.Fatalf("no address for receiver reports: err %v, blind %v", err, m.blind.Load())
	}
}

func TestStreamDisplayKeepsAHeldBackStream(t *testing.T) {
	heldBack := func(m *media) {
		m.heldBack = make(chan struct{})
		m.blind.Store(true)
		close(m.heldBack)
	}
	ds := parseDisplays(duoReply(false, true))

	f := &fakeStreams{outcome: map[int]any{2: heldBack, 1: "picture"}}
	m, nv, err := f.streamer().try(context.Background(), []int{2, 1}, ds)
	if err != nil || m.display != 1 || m.blind.Load() || nv == nil || !reflect.DeepEqual(f.stopped, []int{2}) {
		t.Fatalf("another display streams: got %+v, %+v, %v; stopped %v", m, nv, err, f.stopped)
	}

	f = &fakeStreams{outcome: map[int]any{2: heldBack, 1: heldBack}}
	m, _, err = f.streamer().try(context.Background(), []int{2, 1}, ds)
	if err != nil {
		t.Fatal(err)
	}
	if m.display != 1 || !m.blind.Load() || !reflect.DeepEqual(f.started, []int{2, 1}) || !reflect.DeepEqual(f.stopped, []int{2}) {
		t.Fatalf("streams on %d (blind %v); started %v, stopped %v", m.display, m.blind.Load(), f.started, f.stopped)
	}
}

func TestFromHeldBack(t *testing.T) {
	portrait := screenInfo{Width: 1179, Height: 2556}
	if got := fromHeldBack(screen.Point{X: 590, Y: 1278}, 1180, 2556, portrait); got != (screen.Point{X: 589, Y: 1278}) {
		t.Errorf("portrait, USB picture: %v", got)
	}
	land := screenInfo{Width: 1179, Height: 2556, Orientation: "rot90"}
	if got := fromHeldBack(screen.Point{X: 10, Y: 20}, 2556, 1179, land); got != (screen.Point{X: 20, Y: 2545}) {
		t.Errorf("turned: %v", got)
	}
}

// A recheck that finds the video still held back keeps the held-back
// views; one that finds it back ends them, for their viewers to open views
// of the video.
func TestRecheckVideo(t *testing.T) {
	blind := func() *media {
		m := newFakeStream(t).m
		m.heldBack = make(chan struct{})
		m.blind.Store(true)
		close(m.heldBack)
		return m
	}
	back := false
	d := &Device{l: &link{}, done: make(chan struct{}), log: discard}
	d.startFn = func(context.Context, *link, int) (*media, error) {
		if back {
			f, _ := probeStream(t, false)
			return f.m, nil
		}
		return blind(), nil
	}
	d.hidFn = func(goios.DeviceEntry) (*hidSession, error) { return &hidSession{}, nil }
	d.m, d.hid, d.watchers = blind(), &hidSession{}, 1
	src := &closedView{}
	d.heldViews = map[*heldBackStream]struct{}{{Stream: src, d: d, reason: driver.DegradedUSBCapture}: {}}

	ctx := context.Background()
	if err := d.RecheckVideo(ctx); !errors.Is(err, driver.ErrVideoHeldBack) {
		t.Fatalf("still held back: RecheckVideo = %v", err)
	}
	if n := len(d.openHeldViews()); n != 1 || src.closed {
		t.Fatalf("%d held-back views (closed %v) after a recheck that found no video; want 1 open", n, src.closed)
	}
	back = true
	if err := d.RecheckVideo(ctx); err != nil {
		t.Fatalf("back: RecheckVideo = %v", err)
	}
	if n := len(d.openHeldViews()); n != 0 || !src.closed || d.videoHeldBack() || d.watchers != 0 {
		t.Fatalf("once the video is back: %d held-back views, closed %v, held back %v, %d watchers", n, src.closed, d.videoHeldBack(), d.watchers)
	}
}

type closedView struct {
	driver.Stream
	closed bool
}

func (v *closedView) Close() error { v.closed = true; return nil }
