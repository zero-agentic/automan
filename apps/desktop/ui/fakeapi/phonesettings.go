package fakeapi

import (
	"fmt"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Phone settings with a default for every phone, as the gateway keeps them
// (internal/gateway/phonesettings.go), for background work and the
// connection: the fake reads no network traffic.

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

// SetDefaultBackground sets background work of the phones without their
// own.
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

// SetDefaultConnection connects the iPhones without their own way the
// default way.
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

// followBg gives a phone without its own choice background work as the
// default says. The caller holds a.mu.
func (a *API) followBg(d *device) {
	keepBgPhone(d)
	switch a.defaults.Background {
	case gateway.BackgroundOn:
		d.background = true
	case gateway.BackgroundOff:
		d.background = false
	default:
		d.background = d.bgPhone
	}
}

// keepBgPhone keeps background work as the phone's driver has it before
// anything changes it.
func keepBgPhone(d *device) {
	if !d.bgPhoneKept && !d.ownBg {
		d.bgPhone, d.bgPhoneKept = d.background, true
	}
}
