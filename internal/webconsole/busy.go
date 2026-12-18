package webconsole

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A phone an agent drives could open the console in its own browser and
// answer for itself, so a device that is one of the phones may change
// nothing while an agent's task runs on it, or ran less than
// leaseCooldown ago. Automan knows a phone's tailnet address only for an
// Android phone used away from home (gateway.Away).

const (
	leaseCooldown = 30 * time.Second
	// awayMaxAge is how long a phone's tailnet address is used.
	awayMaxAge = 30 * time.Second
)

// awayCache keeps the phones' tailnet addresses.
type awayCache struct {
	mu sync.Mutex
	at map[string]awayEntry
}

type awayEntry struct {
	addr string
	at   time.Time
}

// addr returns the phone's tailnet address, "" when it has none.
func (c *awayCache) addr(ctx context.Context, f Fleet, id string) string {
	c.mu.Lock()
	e, ok := c.at[id]
	c.mu.Unlock()
	if ok && time.Since(e.at) < awayMaxAge {
		return e.addr
	}
	a, err := f.Away(ctx, id)
	e = awayEntry{at: time.Now()}
	if err == nil && a.On {
		e.addr = a.Addr
	}
	c.mu.Lock()
	if c.at == nil {
		c.at = map[string]awayEntry{}
	}
	c.at[id] = e
	c.mu.Unlock()
	return e.addr
}

// busy returns the phone the visitor's device is, while an agent uses it;
// nil otherwise.
func (s *Server) busy(ctx context.Context, v visitor) *gateway.DeviceView {
	if s.opt.Fleet == nil || v.Device.OS != "android" {
		return nil
	}
	for _, d := range s.opt.Fleet.Devices() {
		if d.Info.Platform != driver.Android {
			continue
		}
		a := s.aways.addr(ctx, s.opt.Fleet, d.Info.ID)
		if a == "" || !slices.ContainsFunc(v.Device.Addrs, func(x netip.Addr) bool { return x.String() == a }) {
			continue
		}
		if d.TaskID != "" || (!d.LeaseEnded.IsZero() && time.Since(d.LeaseEnded) < leaseCooldown) {
			return &d
		}
		return nil
	}
	return nil
}
