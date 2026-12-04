//go:build darwin

package usbcap

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// silence is how long Next waits for a picture: a captured phone sends
// them all the time, still screen or not.
const silence = 10 * time.Second

var lib struct {
	once sync.Once
	err  error

	av, cv uintptr

	poolPush func() uintptr
	poolPop  func(uintptr)

	cmioSetProperty func(obj uint32, addr *cmioAddress, qualSize uint32, qual uintptr, size uint32, data unsafe.Pointer) int32
	dispatchQueue   func(label string, attr uintptr) uintptr
	runLoopMain     func() uintptr

	sampleImageBuffer func(sbuf uintptr) uintptr
	pbLock            func(pb uintptr, flags uint64) int32
	pbUnlock          func(pb uintptr, flags uint64) int32
	pbPlaneBase       func(pb uintptr, plane uintptr) uintptr
	pbPlaneRowBytes   func(pb uintptr, plane uintptr) uintptr
	pbWidth           func(pb uintptr) uintptr
	pbHeight          func(pb uintptr) uintptr
	pbFormat          func(pb uintptr) uint32

	allowOnce sync.Once
	allowErr  error

	delegateOnce  sync.Once
	delegateClass objc.Class
	delegateErr   error
}

type cmioAddress struct {
	Selector, Scope, Element uint32
}

func fourcc(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

func load() error {
	lib.once.Do(func() {
		h := map[string]uintptr{}
		for name, path := range map[string]string{
			"Foundation":     "/System/Library/Frameworks/Foundation.framework/Foundation",
			"AVFoundation":   "/System/Library/Frameworks/AVFoundation.framework/AVFoundation",
			"CoreMedia":      "/System/Library/Frameworks/CoreMedia.framework/CoreMedia",
			"CoreMediaIO":    "/System/Library/Frameworks/CoreMediaIO.framework/CoreMediaIO",
			"CoreVideo":      "/System/Library/Frameworks/CoreVideo.framework/CoreVideo",
			"CoreFoundation": "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation",
			"System":         "/usr/lib/libSystem.B.dylib",
			"objc":           "/usr/lib/libobjc.A.dylib",
		} {
			p, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				lib.err = fmt.Errorf("usbcap: load %s: %w", name, err)
				return
			}
			h[name] = p
		}
		lib.av, lib.cv = h["AVFoundation"], h["CoreVideo"]
		purego.RegisterLibFunc(&lib.poolPush, h["objc"], "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&lib.poolPop, h["objc"], "objc_autoreleasePoolPop")
		purego.RegisterLibFunc(&lib.cmioSetProperty, h["CoreMediaIO"], "CMIOObjectSetPropertyData")
		purego.RegisterLibFunc(&lib.dispatchQueue, h["System"], "dispatch_queue_create")
		purego.RegisterLibFunc(&lib.runLoopMain, h["CoreFoundation"], "CFRunLoopGetMain")
		purego.RegisterLibFunc(&lib.sampleImageBuffer, h["CoreMedia"], "CMSampleBufferGetImageBuffer")
		purego.RegisterLibFunc(&lib.pbLock, h["CoreVideo"], "CVPixelBufferLockBaseAddress")
		purego.RegisterLibFunc(&lib.pbUnlock, h["CoreVideo"], "CVPixelBufferUnlockBaseAddress")
		purego.RegisterLibFunc(&lib.pbPlaneBase, h["CoreVideo"], "CVPixelBufferGetBaseAddressOfPlane")
		purego.RegisterLibFunc(&lib.pbPlaneRowBytes, h["CoreVideo"], "CVPixelBufferGetBytesPerRowOfPlane")
		purego.RegisterLibFunc(&lib.pbWidth, h["CoreVideo"], "CVPixelBufferGetWidth")
		purego.RegisterLibFunc(&lib.pbHeight, h["CoreVideo"], "CVPixelBufferGetHeight")
		purego.RegisterLibFunc(&lib.pbFormat, h["CoreVideo"], "CVPixelBufferGetPixelFormatType")
		if objc.GetClass("AVCaptureSession") == 0 {
			lib.err = errors.New("usbcap: AVFoundation has no capture session")
		}
	})
	return lib.err
}

// constant reads an exported NSString or CFString constant.
func constant(handle uintptr, name string) objc.ID {
	p, err := purego.Dlsym(handle, name)
	if err != nil || p == 0 {
		return 0
	}
	return **(**objc.ID)(unsafe.Pointer(&p))
}

func cPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// pooled runs fn in an autorelease pool, on one thread: a pool popped on
// another thread than its own crashes.
func pooled(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := lib.poolPush()
	defer lib.poolPop(pool)
	fn()
}

func sel(s string) objc.SEL { return objc.RegisterName(s) }

func goString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := objc.Send[uintptr](id, sel("UTF8String"))
	if p == 0 {
		return ""
	}
	b := cPtr(p)
	n := 0
	for *(*byte)(unsafe.Add(b, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(b), n))
}

func nsString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), s)
}

// Allow has CoreMediaIO offer phones on USB as capture devices, notifying
// on the main run loop. Each phone on USB reconnects then, before it shows
// up.
func Allow() error {
	if err := load(); err != nil {
		return err
	}
	lib.allowOnce.Do(func() {
		const systemObject = 1
		glob := fourcc("glob")
		runLoop := lib.runLoopMain()
		addr := cmioAddress{fourcc("rnlp"), glob, 0}
		lib.cmioSetProperty(systemObject, &addr, 0, 0, uint32(unsafe.Sizeof(runLoop)), unsafe.Pointer(&runLoop))
		on := uint32(1)
		addr = cmioAddress{fourcc("yes "), glob, 0}
		if st := lib.cmioSetProperty(systemObject, &addr, 0, 0, 4, unsafe.Pointer(&on)); st != 0 {
			lib.allowErr = fmt.Errorf("usbcap: allow screen capture devices: status %d", st)
		}
	})
	return lib.allowErr
}

// Authorize asks for the camera unless the person answered before, and
// returns ErrDenied unless allowed.
func Authorize(ctx context.Context) error {
	if err := load(); err != nil {
		return err
	}
	cls := objc.ID(objc.GetClass("AVCaptureDevice"))
	video := constant(lib.av, "AVMediaTypeVideo")
	const notDetermined, authorized = 0, 3
	switch objc.Send[int](cls, sel("authorizationStatusForMediaType:"), video) {
	case authorized:
		return nil
	case notDetermined:
	default:
		return ErrDenied
	}
	answer := make(chan bool, 1)
	blk := objc.NewBlock(func(_ objc.Block, granted bool) { answer <- granted })
	defer blk.Release()
	cls.Send(sel("requestAccessForMediaType:completionHandler:"), video, blk)
	select {
	case ok := <-answer:
		if !ok {
			return ErrDenied
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Devices lists the phones offered as capture devices since Allow, waiting
// up to wait for the first.
func Devices(ctx context.Context, wait time.Duration) ([]Device, error) {
	if err := load(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		ds := devices()
		if len(ds) > 0 || time.Now().After(deadline) {
			return ds, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func devices() []Device {
	var out []Device
	pooled(func() {
		muxed := constant(lib.av, "AVMediaTypeMuxed")
		list := objc.ID(objc.GetClass("AVCaptureDevice")).Send(sel("devicesWithMediaType:"), muxed)
		for i := range objc.Send[uint](list, sel("count")) {
			d := list.Send(sel("objectAtIndex:"), i)
			if goString(d.Send(sel("modelID"))) != "iOS Device" {
				continue
			}
			out = append(out, Device{ID: goString(d.Send(sel("uniqueID"))), Name: goString(d.Send(sel("localizedName")))})
		}
	})
	return out
}

// Capture is a running capture of one phone's screen.
type Capture struct {
	session, delegate objc.ID
	minGap            time.Duration

	mu     sync.Mutex
	latest *Frame
	spare  []Frame // buffers Release gave back
	lastAt time.Time
	closed bool
	err    error
	ready  chan struct{} // a picture is waiting, buffered 1
	done   chan struct{}
}

var (
	capMu    sync.Mutex
	captures = map[objc.ID]*Capture{} // by delegate
)

func delegateClass() (objc.Class, error) {
	lib.delegateOnce.Do(func() {
		lib.delegateClass, lib.delegateErr = objc.RegisterClass("AutomanUSBCaptureDelegate", objc.GetClass("NSObject"), nil, nil,
			[]objc.MethodDef{{
				Cmd: sel("captureOutput:didOutputSampleBuffer:fromConnection:"),
				Fn: func(self objc.ID, _ objc.SEL, _ objc.ID, sbuf uintptr, _ objc.ID) {
					capMu.Lock()
					c := captures[self]
					capMu.Unlock()
					if c != nil {
						c.take(sbuf)
					}
				},
			}})
		if lib.delegateErr == nil {
			if p := objc.GetProtocol("AVCaptureVideoDataOutputSampleBufferDelegate"); p != nil {
				lib.delegateClass.AddProtocol(p)
			}
		}
	})
	return lib.delegateClass, lib.delegateErr
}

// Open starts capturing the device id, keeping at most fps pictures a
// second.
func Open(id string, fps int) (c *Capture, err error) {
	if err := load(); err != nil {
		return nil, err
	}
	cls, err := delegateClass()
	if err != nil {
		return nil, err
	}
	pooled(func() { c, err = open(cls, id, fps) })
	return c, err
}

func open(cls objc.Class, id string, fps int) (*Capture, error) {
	dev := objc.ID(objc.GetClass("AVCaptureDevice")).Send(sel("deviceWithUniqueID:"), nsString(id))
	if dev == 0 {
		return nil, ErrNotFound
	}
	var nserr objc.ID
	input := objc.ID(objc.GetClass("AVCaptureDeviceInput")).Send(sel("deviceInputWithDevice:error:"), dev, unsafe.Pointer(&nserr))
	if input == 0 {
		return nil, fmt.Errorf("usbcap: open the capture device: %s", goString(nserr.Send(sel("localizedDescription"))))
	}
	session := objc.ID(objc.GetClass("AVCaptureSession")).Send(sel("new"))
	if !objc.Send[bool](session, sel("canAddInput:"), input) {
		session.Send(sel("release"))
		return nil, errors.New("usbcap: the capture session does not take the phone")
	}
	session.Send(sel("addInput:"), input)
	output := objc.ID(objc.GetClass("AVCaptureVideoDataOutput")).Send(sel("new"))
	num := objc.ID(objc.GetClass("NSNumber")).Send(sel("numberWithUnsignedInt:"), fourcc("420v"))
	settings := objc.ID(objc.GetClass("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"), num,
		constant(lib.cv, "kCVPixelBufferPixelFormatTypeKey"))
	output.Send(sel("setVideoSettings:"), settings)
	output.Send(sel("setAlwaysDiscardsLateVideoFrames:"), true)
	delegate := objc.ID(cls).Send(sel("new"))
	c := &Capture{session: session, delegate: delegate, ready: make(chan struct{}, 1), done: make(chan struct{})}
	if fps > 0 {
		c.minGap = time.Second / time.Duration(fps) * 9 / 10
	}
	capMu.Lock()
	captures[delegate] = c
	capMu.Unlock()
	output.Send(sel("setSampleBufferDelegate:queue:"), delegate, lib.dispatchQueue("app.automan.usbcap", 0))
	ok := objc.Send[bool](session, sel("canAddOutput:"), output)
	if ok {
		session.Send(sel("addOutput:"), output)
	}
	output.Send(sel("release"))
	if !ok {
		c.Close()
		return nil, errors.New("usbcap: the capture session takes no video output")
	}
	session.Send(sel("startRunning"))
	return c, nil
}

// take copies a picture on the capture's queue, at most one per minGap.
func (c *Capture) take(sbuf uintptr) {
	now := time.Now()
	c.mu.Lock()
	if c.closed || now.Sub(c.lastAt) < c.minGap {
		c.mu.Unlock()
		return
	}
	c.lastAt = now
	var buf Frame
	if n := len(c.spare); n > 0 {
		buf, c.spare = c.spare[n-1], c.spare[:n-1]
	}
	c.mu.Unlock()

	pb := lib.sampleImageBuffer(sbuf)
	if pb == 0 || lib.pbFormat(pb) != fourcc("420v") {
		return
	}
	const readOnly = 1
	if lib.pbLock(pb, readOnly) != 0 {
		return
	}
	w, h := int(lib.pbWidth(pb))&^1, int(lib.pbHeight(pb))&^1
	f := Frame{Y: grow(buf.Y, w*h), UV: grow(buf.UV, w*h/2), W: w, H: h, At: now}
	copyPlane(f.Y, pb, 0, w, h)
	copyPlane(f.UV, pb, 1, w, h/2)
	lib.pbUnlock(pb, readOnly)

	c.mu.Lock()
	if old := c.latest; old != nil {
		c.spare = append(c.spare, *old)
	}
	c.latest = &f
	c.mu.Unlock()
	select {
	case c.ready <- struct{}{}:
	default:
	}
}

func grow(b []byte, n int) []byte {
	if cap(b) >= n {
		return b[:n]
	}
	return make([]byte, n)
}

// copyPlane copies a plane's rows, w bytes each, into dst.
func copyPlane(dst []byte, pb uintptr, plane uintptr, w, rows int) {
	base, stride := lib.pbPlaneBase(pb, plane), int(lib.pbPlaneRowBytes(pb, plane))
	if base == 0 {
		return
	}
	src := unsafe.Slice((*byte)(cPtr(base)), stride*rows)
	for y := range rows {
		copy(dst[y*w:(y+1)*w], src[y*stride:y*stride+w])
	}
}

// Next returns the newest picture, waiting for one; give it back with
// Release.
func (c *Capture) Next(ctx context.Context) (Frame, error) {
	t := time.NewTimer(silence)
	defer t.Stop()
	for {
		c.mu.Lock()
		f, closed, err := c.latest, c.closed, c.err
		c.latest = nil
		c.mu.Unlock()
		if closed {
			if err == nil {
				err = errors.New("usbcap: the capture stopped")
			}
			return Frame{}, err
		}
		if f != nil {
			return *f, nil
		}
		select {
		case <-c.ready:
		case <-c.done:
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case <-t.C:
			return Frame{}, fmt.Errorf("usbcap: no picture from the phone for %v", silence)
		}
	}
}

// Release gives a picture's buffers back.
func (c *Capture) Release(f Frame) {
	c.mu.Lock()
	if len(c.spare) < 2 {
		c.spare = append(c.spare, f)
	}
	c.mu.Unlock()
}

// Close stops the capture.
func (c *Capture) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	close(c.done)
	pooled(func() {
		c.session.Send(sel("stopRunning"))
		capMu.Lock()
		delete(captures, c.delegate)
		capMu.Unlock()
		c.session.Send(sel("release"))
		c.delegate.Send(sel("release"))
	})
	return nil
}
