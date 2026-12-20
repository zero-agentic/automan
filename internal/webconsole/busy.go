package webconsole

import (
	"context"
	"errors"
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

// awayCache keeps the phones' tailnet addresses that Automan read.
type awayCache struct {
	mu sync.Mutex
	at map[string]awayEntry
}

type awayEntry struct {
	addr string
	at   time.Time
}

// awayTimeout bounds one reading of a phone's tailnet address.
const awayTimeout = 5 * time.Second

// addr returns the phone's tailnet address, "" when it has none; an error
// when Automan could not tell, which is not kept.
func (c *awayCache) addr(f Fleet, id string) (string, error) {
	c.mu.Lock()
	e, ok := c.at[id]
	c.mu.Unlock()
	if ok && time.Since(e.at) < awayMaxAge {
		return e.addr, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), awayTimeout)
	defer cancel()
	a, err := f.Away(ctx, id)
	if err != nil && !errors.Is(err, driver.ErrUnsupported) {
		return "", err
	}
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
	return e.addr, nil
}

// busy returns a phone an agent uses now that the visitor's device is, or
// may be, nil when none is. On the tailnet, an Android phone whose tailnet
// address Automan could not read counts too. On the local network,
// Automan knows the address only of an Android phone it reaches over
// Wi-Fi (its adb serial).
func (s *Server) busy(v visitor) *gateway.DeviceView {
	if s.opt.Fleet == nil || v.Via == viaLocal || v.Via == viaTailnet && v.Device.OS != "android" {
		return nil
	}
	has := func(a string) bool {
		return slices.ContainsFunc(v.Device.Addrs, func(x netip.Addr) bool { return x.String() == a })
	}
	for _, d := range s.opt.Fleet.Devices() {
		if d.Info.Platform != driver.Android || d.TaskID == "" && (d.LeaseEnded.IsZero() || time.Since(d.LeaseEnded) >= leaseCooldown) {
			continue
		}
		if v.Via == viaLAN {
			if ap, err := netip.ParseAddrPort(d.Info.ID); err == nil && has(ap.Addr().Unmap().String()) {
				return &d
			}
			continue
		}
		a, err := s.aways.addr(s.opt.Fleet, d.Info.ID)
		if err != nil || a != "" && has(a) {
			return &d
		}
	}
	return nil
}
