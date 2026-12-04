//go:build darwin

package usbcap

import (
	"runtime"
	"sync"
	"testing"
)

// An autorelease pool popped on another thread than its own crashed.
func TestDevicesFromGoroutines(t *testing.T) {
	if err := load(); err != nil {
		t.Skip(err)
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			for range 300 {
				devices()
				runtime.Gosched()
			}
		})
	}
	wg.Wait()
}
