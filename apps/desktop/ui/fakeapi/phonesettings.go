package fakeapi

import (
	"fmt"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// PhoneDefaults returns the defaults.
func (a *API) PhoneDefaults() gateway.PhoneDefaults {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.defaults
}

// OwnSettings returns the settings a phone has its own value for.
func (a *API) OwnSettings(deviceID string) []gateway.PhoneSetting {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := a.device(deviceID)
	if d == nil {
		return nil
	}
	var out []gateway.PhoneSetting
	if d.ownBg {
		out = append(out, gateway.SettingBackground)
	}
	if d.ownWay {
		out = append(out, gateway.SettingConnection)
	}
	return out
}

// SetDefaultBackground sets the default background work.
func (a *API) SetDefaultBackground(v gateway.BackgroundDefault) error {
	a.mu.Lock()
	a.defaults.Background = v
	for _, d := range a.devices {
		if !d.ownBg && a.features(d).Background {
			a.followBg(d)
		}
	}
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices})
	return nil
}

// SetDefaultTraffic keeps the default; the fake reads no traffic.
func (a *API) SetDefaultTraffic(on bool) error {
	a.mu.Lock()
	a.defaults.Traffic = on
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices})
	return nil
}

// SetDefaultConnection sets the default connection.
func (a *API) SetDefaultConnection(way string) error {
	a.mu.Lock()
	a.defaults.Connection = way
	for _, d := range a.devices {
		if !d.ownWay && d.info.Platform == driver.IOS {
			goWay(d, way)
		}
	}
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices})
	return nil
}

// FollowDefault has a phone follow the default of a setting again.
func (a *API) FollowDefault(deviceID string, s gateway.PhoneSetting) error {
	a.mu.Lock()
	d := a.device(deviceID)
	if d == nil {
		a.mu.Unlock()
		return fmt.Errorf("fakeapi: no device %q: %w", deviceID, driver.ErrNotFound)
	}
	switch s {
	case gateway.SettingBackground:
		d.ownBg = false
		a.followBg(d)
	case gateway.SettingConnection:
		if d.ownWay {
			d.ownWay = false
			goWay(d, a.defaults.Connection)
		}
	}
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices, DeviceID: deviceID})
	return nil
}

// followBg gives a phone the default background work; By phone keeps what
// it has. The caller holds a.mu.
func (a *API) followBg(d *device) {
	if a.defaults.Background != gateway.BackgroundByPhone {
		d.background = a.defaults.Background == gateway.BackgroundOn
	}
}
