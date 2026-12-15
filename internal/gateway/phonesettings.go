package gateway

import (
	"context"
	"fmt"
	"maps"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/history"
)

// Phone settings with a default for every phone and a value of a phone's
// own (docs/notes/gateway.md, "Phone settings").

// PhoneSetting names a phone setting that has a default.
type PhoneSetting string

const (
	SettingBackground PhoneSetting = "background"
	SettingTraffic    PhoneSetting = "traffic"
	SettingConnection PhoneSetting = "connection"
)

// keyTrafficRoute saves a phone's route switch (capture.go); no default.
const keyTrafficRoute = "traffic_route"

// BackgroundDefault is the default of SettingBackground.
type BackgroundDefault string

const (
	BackgroundByPhone BackgroundDefault = ""   // driver.BackgroundDefaulter
	BackgroundOn      BackgroundDefault = "on" // where background displays work
	BackgroundOff     BackgroundDefault = "off"
)

// PhoneDefaults are the settings of the phones without their own.
type PhoneDefaults struct {
	Background BackgroundDefault
	Traffic    bool
	Connection string // driver.ConnectionAuto or a way of driver.ConnectionChooser
}

// Saved values; "auto" is driver.ConnectionAuto, which the store would
// read as none.
const (
	valueOn   = "on"
	valueOff  = "off"
	valueAuto = "auto"
)

func onOff(on bool) string {
	if on {
		return valueOn
	}
	return valueOff
}

func wayValue(way string) string {
	if way == driver.ConnectionAuto {
		return valueAuto
	}
	return way
}

func valueWay(v string) string {
	if v == valueAuto {
		return driver.ConnectionAuto
	}
	return v
}

// loadPhoneSettings reads the saved settings and gives the connections to
// the providers, before the first discovery.
func (g *Gateway) loadPhoneSettings(st *history.Store) {
	all, err := st.PhoneSettings(context.Background())
	if err != nil {
		g.log.Warn("history: phone settings", "err", err)
		return
	}
	g.mu.Lock()
	for id, kv := range all {
		if id == history.DefaultDevice {
			g.defaults = PhoneDefaults{
				Background: BackgroundDefault(kv[string(SettingBackground)]),
				Traffic:    kv[string(SettingTraffic)] == valueOn,
				Connection: valueWay(kv[string(SettingConnection)]),
			}
			continue
		}
		if v, ok := kv[string(SettingBackground)]; ok {
			g.ownBackground[id] = v == valueOn
		}
		if v, ok := kv[string(SettingTraffic)]; ok {
			g.ownTraffic[id] = v == valueOn
		}
		if v, ok := kv[string(SettingConnection)]; ok {
			g.ownWay[id] = valueWay(v)
		}
		if kv[keyTrafficRoute] == valueOn {
			g.trafficRoute[id] = true
		}
	}
	ways, def := maps.Clone(g.ownWay), g.defaults.Connection
	g.mu.Unlock()
	g.applyConnections(ways, def)
}

// savePhoneSetting saves a value; "" deletes it. Callers hold g.mu, so
// saves keep the order of the changes.
func (g *Gateway) savePhoneSetting(id, key, value string) {
	if g.store == nil {
		return
	}
	g.rec.do(func(ctx context.Context) error { return g.store.SetPhoneSetting(ctx, id, key, value) })
}

// PhoneDefaults returns the settings of the phones without their own.
func (g *Gateway) PhoneDefaults() PhoneDefaults {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.defaults
}

// OwnSettings returns the settings a phone has its own value for.
func (g *Gateway) OwnSettings(deviceID string) []PhoneSetting {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []PhoneSetting
	if _, ok := g.ownBackground[deviceID]; ok {
		out = append(out, SettingBackground)
	}
	if _, ok := g.ownTraffic[deviceID]; ok {
		out = append(out, SettingTraffic)
	}
	if _, ok := g.ownWay[deviceID]; ok {
		out = append(out, SettingConnection)
	}
	return out
}

// SetDefaultBackground sets the default of SettingBackground, from the
// next task.
func (g *Gateway) SetDefaultBackground(v BackgroundDefault) error {
	switch v {
	case BackgroundByPhone, BackgroundOn, BackgroundOff:
	default:
		return fmt.Errorf("background default %q: %w", v, driver.ErrUnsupported)
	}
	g.mu.Lock()
	g.defaults.Background = v
	g.savePhoneSetting(history.DefaultDevice, string(SettingBackground), string(v))
	g.mu.Unlock()
	g.emit(Event{Kind: EventDevices})
	return nil
}

// SetDefaultTraffic sets the default of SettingTraffic; off takes back
// what the person allowed, as SetTraffic does.
func (g *Gateway) SetDefaultTraffic(on bool) error {
	g.mu.Lock()
	if g.defaults.Traffic == on {
		g.mu.Unlock()
		return nil
	}
	g.defaults.Traffic = on
	g.savePhoneSetting(history.DefaultDevice, string(SettingTraffic), onOff(on))
	if !on {
		for id, d := range g.devices {
			if _, own := g.ownTraffic[id]; !own {
				g.trafficOffLocked(d)
			}
		}
	}
	g.mu.Unlock()
	g.captureSoon()
	g.emit(Event{Kind: EventDevices})
	return nil
}

// SetDefaultConnection sets the default of SettingConnection and
// reconnects the phones that follow it, through driver.ConnectionDefaulter.
func (g *Gateway) SetDefaultConnection(way string) error {
	g.mu.Lock()
	if g.defaults.Connection == way {
		g.mu.Unlock()
		return nil
	}
	var moved []*device
	for _, p := range g.opt.Providers {
		cd, ok := p.(driver.ConnectionDefaulter)
		if !ok {
			continue
		}
		if err := cd.SetDefaultConnection(way); err != nil {
			g.mu.Unlock()
			return err
		}
	}
	g.defaults.Connection = way
	g.savePhoneSetting(history.DefaultDevice, string(SettingConnection), wayValue(way))
	for id, d := range g.devices {
		if _, own := g.ownWay[id]; own {
			continue
		}
		if cc, ok := d.provider.(driver.ConnectionDefaulter); ok {
			g.giveWayLocked(cc, id)
			g.rewayLocked(d)
			moved = append(moved, d)
		}
	}
	g.mu.Unlock()
	g.reconnect(moved...)
	return nil
}

// FollowDefault takes back a phone's own value of a setting; the change
// applies as SetBackground, SetTraffic or SetConnection would.
func (g *Gateway) FollowDefault(deviceID string, s PhoneSetting) error {
	switch s {
	case SettingBackground, SettingTraffic, SettingConnection:
	default:
		return fmt.Errorf("phone setting %q: %w", s, driver.ErrUnsupported)
	}
	d, err := g.device(deviceID)
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.savePhoneSetting(d.id, string(s), "")
	var moved *device
	switch s {
	case SettingBackground:
		delete(g.ownBackground, d.id)
	case SettingTraffic:
		was := g.trafficLocked(d.id)
		delete(g.ownTraffic, d.id)
		if was && !g.trafficLocked(d.id) {
			g.trafficOffLocked(d)
		}
	case SettingConnection:
		way, own := g.ownWay[d.id]
		delete(g.ownWay, d.id)
		if cc, ok := d.provider.(driver.ConnectionChooser); own && ok {
			g.giveWayLocked(cc, d.id)
			if way != g.defaults.Connection {
				g.rewayLocked(d)
				moved = d
			}
		}
	}
	g.mu.Unlock()
	switch {
	case moved != nil:
		g.reconnect(moved)
		return nil
	case s == SettingTraffic:
		g.captureSoon()
	}
	g.emit(Event{Kind: EventDevices, DeviceID: d.id})
	return nil
}

// trafficLocked is Traffic; the caller holds g.mu.
func (g *Gateway) trafficLocked(id string) bool {
	if on, own := g.ownTraffic[id]; own {
		return on
	}
	return g.defaults.Traffic
}

// trafficOffLocked drops a phone's route switch, what the person allowed
// and what was captured. The caller holds g.mu.
func (g *Gateway) trafficOffLocked(d *device) {
	if g.trafficRoute[d.id] {
		delete(g.trafficRoute, d.id)
		g.savePhoneSetting(d.id, keyTrafficRoute, onOff(false))
	}
	if l := d.lease; l != nil {
		l.trafficGranted, l.trafficBodiesGranted = false, false
	}
	g.dropTraffic(d.id)
}

// chosenLocked is the person's connection for a phone, its own or the
// default; only driver.ConnectionAuto lets tasks move it (taskconn.go). The
// caller holds g.mu.
func (g *Gateway) chosenLocked(id string) string {
	if way, own := g.ownWay[id]; own {
		return way
	}
	return g.defaults.Connection
}

// giveWayLocked gives the provider the person's connection for a phone.
// The caller holds g.mu.
func (g *Gateway) giveWayLocked(cc driver.ConnectionChooser, id string) {
	if way, own := g.ownWay[id]; own {
		if err := cc.SetConnection(id, way); err != nil {
			g.log.Warn("connection", "device", id, "way", way, "err", err)
		}
		return
	}
	followDefault(cc, id)
}

// followDefault has the provider drop a phone's own connection.
func followDefault(cc driver.ConnectionChooser, id string) {
	if cd, ok := cc.(driver.ConnectionDefaulter); ok {
		cd.FollowDefault(id)
		return
	}
	_ = cc.SetConnection(id, driver.ConnectionAuto)
}
