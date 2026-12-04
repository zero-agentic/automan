package ios

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/ios/usbcap"
	"github.com/zero-agentic/automan/internal/screen"
)

const (
	usbFPS     = 30
	usbBitRate = 8_000_000
	usbFind    = 20 * time.Second // a phone reconnects before it shows up: about 9 s seen
)

// usbChosen holds the UDIDs of the phones shown over USB screen capture
// while held back. It outlives Device, as turning capture on reconnects the
// phone.
var usbChosen sync.Map

// heldBackStream is a view of the screen while the display stream is held
// back (errVideoHeldBack): screenshots, or USB screen capture. The picture
// is upright. It outlives the display stream, which a recheck starts again,
// and ends once the video is back (startStream) or the device closes.
type heldBackStream struct {
	driver.Stream
	d      *Device
	reason string // a driver.Degraded reason
	once   sync.Once
}

// heldBackStream opens a view while the display stream is held back. The
// caller counted the view (watch); a failed open uncounts it.
func (d *Device) heldBackStream(ctx context.Context) (driver.Stream, error) {
	var src driver.Stream
	reason := driver.DegradedVideoHeldBack
	if _, ok := usbChosen.Load(d.info.ID); ok && d.info.Connection == "usb" {
		uctx, cancel := context.WithCancel(ctx)
		go func() {
			select {
			case <-d.done: // as when the phone reconnects
				cancel()
			case <-uctx.Done():
			}
		}()
		s, err := d.usbStream(uctx)
		switch {
		case err == nil:
			src, reason = s, driver.DegradedUSBCapture
		case uctx.Err() != nil:
			d.unwatch()
			return nil, err
		default:
			usbChosen.Delete(d.info.ID)
			reason = driver.DegradedUSBCaptureFailed
			d.log.Warn("iphone: USB screen capture did not start; showing screenshots", "device", d.info.ID, "err", err)
		}
	}
	if src == nil {
		s := d.display()
		var err error
		src, err = startFrameStreamLog(ctx, d.log, func(context.Context) (frameSource, error) {
			return &shotSource{d: d}, nil
		}, s.Width, s.Height)
		if err != nil {
			d.unwatch()
			return nil, err
		}
	}
	hs := &heldBackStream{Stream: src, d: d, reason: reason}
	d.mu.Lock()
	closed := d.closed
	if !closed {
		if d.heldViews == nil {
			d.heldViews = map[*heldBackStream]struct{}{}
		}
		d.heldViews[hs] = struct{}{}
	}
	d.mu.Unlock()
	if closed {
		hs.Close()
		return nil, fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	return hs, nil
}

// Degraded implements driver.DegradedStream.
func (s *heldBackStream) Degraded() string { return s.reason }

func (s *heldBackStream) Close() error {
	var err error
	s.once.Do(func() {
		s.d.mu.Lock()
		delete(s.d.heldViews, s)
		s.d.mu.Unlock()
		s.d.unwatch()
		err = s.Stream.Close()
	})
	return err
}

func (d *Device) openHeldViews() []*heldBackStream {
	d.mu.Lock()
	defer d.mu.Unlock()
	views := make([]*heldBackStream, 0, len(d.heldViews))
	for v := range d.heldViews {
		views = append(views, v)
	}
	return views
}

// heldPicture is the picture size of an open held-back view; zero when
// none is open.
func (d *Device) heldPicture() (int, int) {
	for _, v := range d.openHeldViews() {
		if w, h := v.Size(); w > 0 && h > 0 {
			return w, h
		}
	}
	return 0, 0
}

// fromHeldBack converts a point in a held-back view's upright pw×ph
// picture to the display's own frame, which Touch takes.
func fromHeldBack(p screen.Point, pw, ph int, s screenInfo) screen.Point {
	uw, uh := turnSize(s.Width, s.Height, s.turn())
	if pw > 0 && ph > 0 && (pw != uw || ph != uh) {
		p = screen.Point{X: p.X * uw / pw, Y: p.Y * uh / ph}
	}
	return turnPoint(p, uw, uh, s.turn().inverse())
}

// endHeldViews ends the open held-back views; their viewers open new ones.
func (d *Device) endHeldViews() {
	for _, v := range d.openHeldViews() {
		v.Close()
	}
}

func (d *Device) videoHeldBack() bool {
	d.mu.Lock()
	m := d.m
	d.mu.Unlock()
	return m != nil && !m.stopped.Load() && m.blind.Load()
}

// While a held-back view is open, the display stream starts again every
// heldRecheck, doubling up to heldRecheckMax, to see whether the video is
// back: the stream that turned blind gets nothing even once the VPN is off.
// A restart takes input away for some seconds (videoSilence and more while
// still held back), so it waits for heldQuiet without input. A stream that
// stopped (errVideoBack) starts again at once, unless the last start failed.
const (
	heldRecheck    = 20 * time.Second
	heldRecheckMax = 2 * time.Minute
	heldQuiet      = 10 * time.Second
	heldCheck      = 2 * time.Second
)

// heldLoop rechecks held-back video (above) until the device closes.
func (d *Device) heldLoop() {
	t := time.NewTicker(heldCheck)
	defer t.Stop()
	var next time.Time
	every, failed := heldRecheck, false
	for {
		select {
		case <-t.C:
		case <-d.done:
			return
		}
		now := time.Now()
		if len(d.openHeldViews()) == 0 {
			next, every, failed = time.Time{}, heldRecheck, false
			continue
		}
		if next.IsZero() {
			next = now.Add(every)
		}
		due := !now.Before(next) && idleSince(now, heldQuiet, d.lastInputAt())
		if !due && (failed || d.Capturing()) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), restartTimeout)
		var err error
		if due {
			err = d.RecheckVideo(ctx)
		} else {
			_, _, err = d.live(ctx) // starts it only when none runs
		}
		cancel()
		failed = err != nil && !errors.Is(err, driver.ErrVideoHeldBack)
		if failed {
			d.log.Warn("iphone: rechecking the held-back video", "device", d.info.ID, "err", err)
		}
		if due {
			every = min(2*every, heldRecheckMax)
		}
		next = time.Now().Add(every)
	}
}

// RecheckVideo implements driver.VideoRechecker.
func (d *Device) RecheckVideo(ctx context.Context) error {
	d.restartMu.Lock()
	defer d.restartMu.Unlock()
	d.mu.Lock()
	closed, m := d.closed, d.m
	d.mu.Unlock()
	if closed {
		return fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	if m != nil && !m.stopped.Load() && !m.blind.Load() {
		return nil
	}
	if err := d.restartMedia(ctx); err != nil {
		err = mediaInUseStep(err)
		d.restartFailedAt, d.restartErr = time.Now(), err
		return err
	}
	if d.videoHeldBack() {
		return driver.ErrVideoHeldBack
	}
	return nil
}

// leaveHeldViews ends the held-back views once a stream that is not held
// back started; their viewers open views of it.
func (d *Device) leaveHeldViews(m *media) {
	if m.blind.Load() || len(d.openHeldViews()) == 0 {
		return
	}
	d.log.Info("iphone: the phone's video is back", "device", d.info.ID)
	d.endHeldViews()
}

// SetUSBCapture implements driver.USBCapturer. Turning it on reconnects
// the phone; the views that open after it use the capture.
func (d *Device) SetUSBCapture(ctx context.Context, on bool) error {
	if !on {
		usbChosen.Delete(d.info.ID)
		d.endHeldViews()
		return nil
	}
	if d.info.Connection != "usb" {
		return fmt.Errorf("%w: the phone is not on a cable", driver.ErrUnsupported)
	}
	if err := usbcap.Authorize(ctx); err != nil {
		return usbError(err)
	}
	if err := usbcap.Allow(); err != nil {
		return usbError(err)
	}
	usbChosen.Store(d.info.ID, struct{}{})
	d.log.Info("iphone: showing the held-back screen over USB screen capture", "device", d.info.ID)
	d.endHeldViews()
	return nil
}

func usbError(err error) error {
	switch {
	case errors.Is(err, usbcap.ErrDenied):
		return driver.ErrUSBCaptureDenied
	case errors.Is(err, usbcap.ErrUnsupported):
		return fmt.Errorf("%w: %w", driver.ErrUnsupported, err)
	}
	return err
}

func (d *Device) usbStream(ctx context.Context) (driver.Stream, error) {
	ds, err := usbcap.Devices(ctx, usbFind)
	if err != nil {
		return nil, err
	}
	dev, ok := usbcap.Pick(ds, d.info.Name)
	if !ok {
		return nil, fmt.Errorf("%w (%d capture devices)", usbcap.ErrNotFound, len(ds))
	}
	return startFrameStreamRate(ctx, d.log, func(context.Context) (frameSource, error) {
		c, err := usbcap.Open(dev.ID, usbFPS)
		if err != nil {
			return nil, err
		}
		return &usbSource{c: c}, nil
	}, usbFPS, usbBitRate)
}

type usbSource struct{ c *usbcap.Capture }

func (s *usbSource) next(ctx context.Context) (frame, error) {
	f, err := s.c.Next(ctx)
	if err != nil {
		return frame{}, err
	}
	return frame{
		key:     pictureKey(f.Y, f.UV),
		nv12:    func() ([]byte, []byte, int, int) { return f.Y, f.UV, f.W, f.H },
		release: func() { s.c.Release(f) },
	}, nil
}

func (s *usbSource) Close() error { return s.c.Close() }

// pictureKey hashes all of a picture's bytes: the capture repeats a still
// screen, and a blinking caret is a change.
func pictureKey(planes ...[]byte) uint64 {
	var h maphash.Hash
	h.SetSeed(keySeed)
	for _, p := range planes {
		h.Write(p)
	}
	return h.Sum64()
}

var keySeed = maphash.MakeSeed()

var (
	_ driver.DegradedStream = (*heldBackStream)(nil)
	_ driver.USBCapturer    = (*Device)(nil)
	_ driver.VideoRechecker = (*Device)(nil)
)
