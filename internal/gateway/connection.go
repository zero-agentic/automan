package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
)

// How Automan connects to each phone, for drivers that can do it more than
// one way (driver.ConnectionChooser; iPhone: CoreDevice or WebDriverAgent).
// The person chooses in Settings › Phones, for every phone (the default,
// phonesettings.go) or for one; the choice is saved and applied by
// reconnecting the phones it changes at once.

// applyConnections hands the saved choices to the providers that take them:
// the phones' own, and the default to those that take one. Ids are unique
// across platforms, so each provider just keeps the ones it will see.
func (g *Gateway) applyConnections(ways map[string]string, def string) {
	for _, p := range g.opt.Providers {
		cc, ok := p.(driver.ConnectionChooser)
		if !ok {
			continue
		}
		if cd, ok := p.(driver.ConnectionDefaulter); ok {
			if err := cd.SetDefaultConnection(def); err != nil {
				g.log.Warn("saved default connection", "way", def, "err", err)
			}
		}
		for id, way := range ways {
			if err := cc.SetConnection(id, way); err != nil {
				g.log.Warn("saved connection", "device", id, "way", way, "err", err)
			}
		}
	}
}

// chooser returns the provider of a phone that offers a choice of
// connections.
func (g *Gateway) chooser(deviceID string) (*device, driver.ConnectionChooser, error) {
	d, err := g.device(deviceID)
	if err != nil {
		return nil, nil, err
	}
	g.mu.Lock()
	p := d.provider
	g.mu.Unlock()
	cc, ok := p.(driver.ConnectionChooser)
	if !ok {
		return nil, nil, fmt.Errorf("%s connects only one way: %w", d.name(), driver.ErrUnsupported)
	}
	return d, cc, nil
}

// Connections describes how a phone can be connected and how it is now, or
// returns driver.ErrUnsupported for a phone whose driver has one way only.
func (g *Gateway) Connections(ctx context.Context, deviceID string) (driver.Connections, error) {
	d, cc, err := g.chooser(deviceID)
	if err != nil {
		return driver.Connections{}, err
	}
	return cc.Connections(ctx, d.id), nil
}

// reconnectTimeout bounds the discovery pass that reopens a phone after its
// connection changed.
const reconnectTimeout = 60 * time.Second

// SetConnection chooses how Automan connects to a phone, its own whatever
// the default (a Connection ID, driver.ConnectionAuto for the driver's own
// rule), saves it and reconnects the phone that way now. A task on the
// phone survives the switch like a short disconnection
// (Options.ReconnectGrace). A way the phone cannot use is still kept: the
// phone then shows why, and how to fix it, until it can, or the person
// chooses another.
func (g *Gateway) SetConnection(deviceID, way string) error {
	d, cc, err := g.chooser(deviceID)
	if err != nil {
		return err
	}
	// Under g.mu, so that a task's move (switchTo) cannot give the
	// provider another way after this one.
	g.mu.Lock()
	if err := cc.SetConnection(d.id, way); err != nil {
		g.mu.Unlock()
		return err
	}
	g.ownWay[d.id] = way
	g.savePhoneSetting(d.id, string(SettingConnection), wayValue(way))
	g.rewayLocked(d)
	g.mu.Unlock()
	g.reconnect(d)
	return nil
}

// rewayLocked follows a change of the connection the person chose for a
// phone, which the provider has: it beats a task's (taskconn.go), and calls
// wait while the phone reconnects. The caller holds g.mu, and calls
// reconnect after.
func (g *Gateway) rewayLocked(d *device) {
	forgetTaskWay(d)
	d.moving = time.Now().Add(moveWait)
}

// reconnect takes phones offline and discovers again, so that they come
// back the way the person chose.
func (g *Gateway) reconnect(ds ...*device) {
	if len(ds) == 0 {
		return
	}
	for _, d := range ds {
		g.setOffline(d, "reconnecting the way you chose")
		g.emit(Event{Kind: EventDevices, DeviceID: d.id})
	}
	go func() {
		ctx, cancel := context.WithTimeout(g.ctx, reconnectTimeout)
		defer cancel()
		g.discover(ctx)
	}()
}
