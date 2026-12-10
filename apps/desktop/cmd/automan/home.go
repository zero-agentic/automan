package main

import (
	"github.com/zero-agentic/automan/internal/driver/android/adb"
	"github.com/zero-agentic/automan/internal/home"
)

// resolveHome is the home a command works in: ~/.automan, or its fake home
// with --fake. Automan's own adb is copied into the real home's cache.
func resolveHome(fake bool) (home.Home, error) {
	h, err := home.Resolve()
	if err != nil {
		return home.Home{}, err
	}
	adb.CacheDir = h.ADBCache()
	if fake {
		return h.Fake(), nil
	}
	return h, nil
}
