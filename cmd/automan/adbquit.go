package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/zero-agentic/automan/internal/driver/android/adb"
)

// stopADBAtQuit stops the adb server of the adb that comes with Automan as
// Automan quits, once its gateway has closed, when Settings › Advanced ›
// Stop adb when Automan quits is on (adb.Client.StopAutomanADB: never another
// adb's server, nor one another program is connected to).
//
// It keeps the server when Automan quits to start again at once: for an
// update, or when the app takes over from a daemon. Both leave the restart
// marker (update.Restarting), which the caller reads as the quit begins:
// the next Automan removes it once it runs. The next Automan uses the server
// that runs, so phones on a cable stay connected through the restart.
func stopADBAtQuit(on, fake, restarting bool, log *slog.Logger) {
	if !on || fake {
		return
	}
	if restarting {
		log.Info("android: kept the adb server for the Automan that starts next")
		return
	}
	// Quitting stays quick: the checks take tens of milliseconds, the
	// server stops at once.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	start := time.Now()
	err := (&adb.Client{}).StopAutomanADB(ctx)
	switch {
	case err == nil:
		log.Info("android: stopped Automan's adb server", "took", time.Since(start).Round(time.Millisecond))
	case errors.Is(err, adb.ErrNotOwnServer):
		// None runs, or another adb's: not Automan's to stop.
	case errors.Is(err, adb.ErrServerInUse):
		log.Info("android: left Automan's adb server running: another program uses it", "err", err)
	default:
		log.Warn("android: stopping Automan's adb server", "err", err)
	}
}
