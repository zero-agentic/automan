package webconsole

import (
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/screen"
)

func TestToPicture(t *testing.T) {
	// A 100×200 stream picture (portrait as the phone sends it).
	for _, tc := range []struct {
		x, y float64
		turn int
		want screen.Point
	}{
		{0, 0, 0, screen.Point{X: 0, Y: 0}},
		{0.5, 0.25, 0, screen.Point{X: 50, Y: 50}},
		{1, 1, 0, screen.Point{X: 99, Y: 199}}, // clamped inside
		// Turned once clockwise for the page: the page's top-left corner
		// is the picture's bottom-left.
		{0, 0, 1, screen.Point{X: 0, Y: 199}},
		{1, 0, 1, screen.Point{X: 0, Y: 0}},
		{0, 1, 1, screen.Point{X: 99, Y: 199}},
		{0, 0, 2, screen.Point{X: 99, Y: 199}},
		{0, 0, 3, screen.Point{X: 99, Y: 0}},
		{1, 1, 3, screen.Point{X: 0, Y: 199}},
		{-3, 7, 0, screen.Point{X: 0, Y: 199}}, // outside the picture
	} {
		if got := toPicture(tc.x, tc.y, 100, 200, tc.turn); got != tc.want {
			t.Errorf("toPicture(%v, %v, turn %d) = %v, want %v", tc.x, tc.y, tc.turn, got, tc.want)
		}
	}
}

// controlConn connects with the control token and reads up to the phone's
// configuration, so touches have a picture size.
func TestInputLimits(t *testing.T) {
	s := New(Options{})
	ss := &session{s: s, device: "p1", w: 100, h: 200, keys: keyBurst, keysAt: time.Now(), done: make(chan struct{})}
	ss.cond = sync.NewCond(&ss.mu) // no run: the gateway never takes the queue
	for range 3 * maxQueue {
		ss.touch(driver.TouchDown, 0.5, 0.5, 0)
		ss.touch(driver.TouchMove, 0.6, 0.6, 0)
		ss.touch(driver.TouchMove, 0.7, 0.7, 0)
		ss.touch(driver.TouchUp, 0.7, 0.7, 0)
	}
	if n := len(ss.queue); n > maxQueue+3 {
		t.Fatalf("queue of %d, want at most about %d", n, maxQueue)
	}
	if ss.down {
		t.Fatal("a dropped down left the finger down")
	}

	ss = &session{s: s, device: "p1", w: 100, h: 200, done: make(chan struct{})}
	ss.cond = sync.NewCond(&ss.mu)
	now := time.Now()
	ss.keys, ss.keysAt = keyBurst, now
	n := 0
	for range 20 {
		if ss.takeKeyLocked(now) {
			n++
		}
	}
	if n != keyBurst {
		t.Fatalf("%d keys at once, want %d", n, keyBurst)
	}
	if !ss.takeKeyLocked(now.Add(time.Second / keyRate)) {
		t.Fatal("no key after waiting for one")
	}
}
