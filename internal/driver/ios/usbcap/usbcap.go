// Package usbcap takes an iPhone's or iPad's screen over the USB cable, as
// QuickTime Player does: CoreMediaIO lists the phone as a capture device
// once screen capture devices are allowed, and AVFoundation gives its
// pictures. macOS only.
//
// macOS counts the capture as camera use. AVFoundation finds devices on the main run
// loop, which the caller must keep running.
package usbcap

import (
	"errors"
	"time"
)

var (
	ErrUnsupported = errors.New("USB screen capture works on macOS only")
	ErrDenied      = errors.New("macOS does not let Automan use the camera, which USB screen capture needs")
	ErrNotFound    = errors.New("the phone does not show up as a USB capture device")
)

// Device is a phone macOS offers as a capture device.
type Device struct {
	ID   string // not the phone's UDID
	Name string
}

// Frame is one NV12 picture (video range). W and H are even.
type Frame struct {
	Y, UV []byte
	W, H  int
	At    time.Time
}

// Pick returns the device named name, else the only one; ok is false when
// none or several match.
func Pick(ds []Device, name string) (Device, bool) {
	var named []Device
	for _, d := range ds {
		if d.Name == name {
			named = append(named, d)
		}
	}
	switch {
	case len(named) == 1:
		return named[0], true
	case len(named) == 0 && len(ds) == 1:
		return ds[0], true
	}
	return Device{}, false
}
