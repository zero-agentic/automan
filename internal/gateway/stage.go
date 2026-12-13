package gateway

import (
	"context"
	"errors"
	"fmt"
	"image"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// SetStagePolicy sets or clears (when stage is nil) the RPA step policy
// override on the task currently leased on deviceID.
func (g *Gateway) SetStagePolicy(deviceID string, stage *policy.StageOverride) error {
	d, err := g.device(deviceID)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if d.lease == nil {
		return errors.New("no task is running on this phone")
	}
	d.lease.stage = stage.Clone()
	return nil
}

// StagePolicy returns a copy of the active RPA step policy on deviceID,
// or nil when none is set.
func (g *Gateway) StagePolicy(deviceID string) *policy.StageOverride {
	d, err := g.device(deviceID)
	if err != nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if d.lease == nil {
		return nil
	}
	return d.lease.stage.Clone()
}

// DeviceApps lists the apps installed on deviceID.
func (g *Gateway) DeviceApps(ctx context.Context, deviceID string) ([]InstalledApp, error) {
	d, err := g.device(deviceID)
	if err != nil {
		return nil, err
	}
	dev := g.driverOf(d)
	if dev == nil {
		return nil, fmt.Errorf("%s is offline", d.name())
	}
	apps, err := dev.Apps(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]InstalledApp, 0, len(apps))
	for _, a := range apps {
		_, blocked := g.policy.Blocked(screen.App{ID: a.ID, Name: a.Name})
		out = append(out, InstalledApp{
			ID:      a.ID,
			Name:    a.Name,
			Aliases: a.Aliases,
			Phone:   d.name(),
			System:  a.System,
			Blocked: blocked,
		})
	}
	return out, nil
}

// ObserveScreen reads the current screen of deviceID for deterministic
// verification. Blocked apps are redacted just as agent observations are.
func (g *Gateway) ObserveScreen(ctx context.Context, deviceID string) (*screen.Screen, error) {
	d, err := g.device(deviceID)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	l := d.lease
	dev := d.dev
	if l != nil && l.bg != nil {
		dev = l.bg
	}
	g.mu.Unlock()
	if dev == nil {
		return nil, fmt.Errorf("%s is offline", d.name())
	}
	cur, err := dev.Observe(ctx, driver.ObserveOptions{MayCapture: func(s *screen.Screen) bool { return g.mayCapture(d, s) }})
	if err != nil {
		return nil, err
	}
	if l != nil {
		view, rule := g.agentView(l, cur)
		if rule != "" {
			return &screen.Screen{App: screen.App{Name: "blocked app"}}, nil
		}
		return view, nil
	}
	if _, blocked := g.policy.Blocked(cur.App); blocked {
		return &screen.Screen{App: screen.App{Name: "blocked app"}}, nil
	}
	return cur, nil
}

// Screenshot captures a screenshot of deviceID for L2 visual verification,
// returning an error if the foreground app is blocked so pixels of blocked
// apps never leave the gateway.
func (g *Gateway) Screenshot(ctx context.Context, deviceID string) (image.Image, error) {
	d, err := g.device(deviceID)
	if err != nil {
		return nil, err
	}
	cur, err := g.ObserveScreen(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if cur == nil || cur.App.Name == "blocked app" && cur.App.ID == "" {
		return nil, errors.New("cannot capture screenshot of a blocked app")
	}
	img := g.rawShot(ctx, d, cur)
	if img == nil {
		return nil, errors.New("no screenshot available")
	}
	return img, nil
}
