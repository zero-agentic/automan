package gateway

import (
	"context"
	"slices"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
)

// TestDefaultTraffic: phones without their own choice follow the default,
// a phone's own choice wins until FollowDefault, both survive a restart, and
// turning the default off takes back what the person allowed in the
// running tasks of the phones that follow it.
func TestDefaultTraffic(t *testing.T) {
	dir := t.TempDir()
	open := func() *Gateway {
		t.Helper()
		g, err := newGateway(Options{Policy: testPolicy(t), DataDir: dir, NoScreenshots: true})
		if err != nil {
			t.Fatal(err)
		}
		g.mu.Lock()
		for _, id := range []string{"pixel", "mi"} {
			d := &device{id: id}
			d.lease = &lease{dev: d, trafficGranted: true, trafficBodiesGranted: true}
			g.devices[id] = d
		}
		g.mu.Unlock()
		return g
	}
	// close ends no task: the leases are only for the grants.
	close := func(g *Gateway) {
		g.mu.Lock()
		for _, d := range g.devices {
			d.lease = nil
		}
		g.mu.Unlock()
		g.Close()
	}
	g := open()
	if err := g.SetDefaultTraffic(true); err != nil {
		t.Fatal(err)
	}
	if err := g.SetTraffic("mi", true); err != nil {
		t.Fatal(err)
	}
	if !g.Traffic("pixel") || len(g.OwnSettings("pixel")) != 0 {
		t.Fatalf("pixel: %v, own %v; want on by default", g.Traffic("pixel"), g.OwnSettings("pixel"))
	}
	if err := g.SetDefaultTraffic(false); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	pixel, mi := g.devices["pixel"].lease, g.devices["mi"].lease
	g.mu.Unlock()
	if pixel.trafficGranted || pixel.trafficBodiesGranted {
		t.Error("the default turned off kept what was allowed on the phone that follows it")
	}
	if !mi.trafficGranted || !g.Traffic("mi") {
		t.Error("the default turned off what a phone's own choice turned on")
	}
	if err := g.SetDefaultTraffic(true); err != nil {
		t.Fatal(err)
	}
	if err := g.SetTraffic("pixel", false); err != nil {
		t.Fatal(err)
	}
	close(g)

	g = open()
	defer close(g)
	if d := g.PhoneDefaults(); !d.Traffic {
		t.Fatalf("defaults after a restart: %+v", d)
	}
	if g.Traffic("pixel") || !slices.Equal(g.OwnSettings("pixel"), []PhoneSetting{SettingTraffic}) {
		t.Fatalf("pixel after a restart: %v, own %v; want its own off", g.Traffic("pixel"), g.OwnSettings("pixel"))
	}
	if err := g.FollowDefault("pixel", SettingTraffic); err != nil {
		t.Fatal(err)
	}
	if !g.Traffic("pixel") || len(g.OwnSettings("pixel")) != 0 {
		t.Fatalf("pixel following the default: %v, own %v", g.Traffic("pixel"), g.OwnSettings("pixel"))
	}
	if err := g.FollowDefault("pixel", "volume"); err == nil {
		t.Fatal("a setting without a default was taken")
	}
}

// TestDefaultBackground: the default is the driver's until the person sets
// one, on applies only where background displays work, and a phone's own
// choice wins.
func TestDefaultBackground(t *testing.T) {
	x := newExtraDev("pixel", "Pixel 9")
	g := newExtraGateway(t, x, func(o *Options) {
		o.Providers = []driver.Provider{defaultBgProvider{extraProvider{demo.NewProvider(driver.Android, x.Device), x}}}
	})
	if !g.Background("pixel") {
		t.Fatal("off by default on a phone whose driver wants it")
	}
	if err := g.SetDefaultBackground(BackgroundOff); err != nil {
		t.Fatal(err)
	}
	if g.Background("pixel") {
		t.Fatal("on with the default off")
	}
	if err := g.SetBackground("pixel", true); err != nil {
		t.Fatal(err)
	}
	if !g.Background("pixel") {
		t.Fatal("the phone's own choice did not win")
	}
	if err := g.FollowDefault("pixel", SettingBackground); err != nil {
		t.Fatal(err)
	}
	if g.Background("pixel") || len(g.OwnSettings("pixel")) != 0 {
		t.Fatalf("following the default: %v, own %v", g.Background("pixel"), g.OwnSettings("pixel"))
	}
	if err := g.SetDefaultBackground("sometimes"); err == nil {
		t.Fatal("an unknown default was taken")
	}

	old := newExtraDev("pixel", "Pixel 3")
	g2 := newExtraGateway(t, old, func(o *Options) {
		o.Providers = []driver.Provider{oldAndroidProvider{extraProvider{demo.NewProvider(driver.Android, old.Device), old}}}
	})
	if err := g2.SetDefaultBackground(BackgroundOn); err != nil {
		t.Fatal(err)
	}
	if g2.Background("pixel") {
		t.Fatal("on by default where background displays do not work")
	}
}

// TestDefaultConnection: a new default reconnects the phones that follow
// it, not one with its own way; FollowDefault reconnects that one the
// default way; and after a restart the first Open already goes the
// default way.
func TestDefaultConnection(t *testing.T) {
	dir := t.TempDir()
	newChooser := func() *choosingProvider {
		return &choosingProvider{Provider: demo.NewProvider(driver.Android, demo.NewDevice("pixel", "Pixel 9", driver.Android))}
	}
	opened := func(cp *choosingProvider, n int, way string) {
		t.Helper()
		waitUntil(t, "the phone reconnected "+way, func() bool {
			cp.mu.Lock()
			defer cp.mu.Unlock()
			return len(cp.openWays) >= n && cp.openWays[n-1] == way
		})
	}
	cp := newChooser()
	g, _ := newTestGateway(t, func(o *Options) { o.Providers = []driver.Provider{cp}; o.DataDir = dir })
	opened(cp, 1, driver.ConnectionAuto)
	if err := g.SetDefaultConnection("wda"); err != nil {
		t.Fatal(err)
	}
	opened(cp, 2, "wda")
	if len(g.OwnSettings("pixel")) != 0 {
		t.Fatalf("own %v after a new default", g.OwnSettings("pixel"))
	}
	if err := g.SetConnection("pixel", driver.ConnectionAuto); err != nil {
		t.Fatal(err)
	}
	opened(cp, 3, driver.ConnectionAuto)
	if err := g.SetDefaultConnection("coredevice"); err != nil {
		t.Fatal(err)
	}
	if way, _ := cp.state(); way != driver.ConnectionAuto {
		t.Fatalf("the phone's own Automatic became %q with a new default", way)
	}
	if err := g.FollowDefault("pixel", SettingConnection); err != nil {
		t.Fatal(err)
	}
	opened(cp, 4, "coredevice")
	g.Close()

	cp2 := newChooser()
	g2, _ := newTestGateway(t, func(o *Options) { o.Providers = []driver.Provider{cp2}; o.DataDir = dir })
	defer g2.Close()
	opened(cp2, 1, "coredevice")
	if d := g2.PhoneDefaults(); d.Connection != "coredevice" {
		t.Fatalf("defaults after a restart: %+v", d)
	}
	saved, err := g2.store.PhoneSettings(context.Background())
	if err != nil || len(saved["pixel"]) != 0 {
		t.Fatalf("saved %v, %v; want the phone following the default", saved, err)
	}
}
