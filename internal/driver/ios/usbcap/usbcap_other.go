//go:build !darwin

package usbcap

import (
	"context"
	"time"
)

func Authorize(context.Context) error { return ErrUnsupported }

func Allow() error { return ErrUnsupported }

func Devices(context.Context, time.Duration) ([]Device, error) { return nil, ErrUnsupported }

type Capture struct{}

func Open(string, int) (*Capture, error) { return nil, ErrUnsupported }

func (c *Capture) Next(context.Context) (Frame, error) { return Frame{}, ErrUnsupported }

func (c *Capture) Close() error { return nil }

func (c *Capture) Release(Frame) {}
