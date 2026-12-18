package webconsole

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/tailnet"
)

// Refusal says why a request's device may not use the console.
type Refusal string

const (
	// RefusedNoOwner: this computer has no owner on the tailnet, as when
	// it is tagged or Tailscale is not running.
	RefusedNoOwner Refusal = "no_owner"
	// RefusedSelf: the request comes from this computer.
	RefusedSelf Refusal = "self"
	// RefusedUnknown: no device on the tailnet has the request's address,
	// or the address is on another network this computer is on too, where
	// any device could take it.
	RefusedUnknown Refusal = "unknown"
	// RefusedTagged: the device belongs to tags rather than a person.
	RefusedTagged Refusal = "tagged"
	// RefusedOtherUser: the device is signed in as another person.
	RefusedOtherUser Refusal = "other_user"
)

// visitor is who a request comes from: a device on the tailnet, which may
// use the console unless Refused says why not.
type visitor struct {
	Device   tailnet.Device
	Computer string // this computer's name on the tailnet
	Refused  Refusal
}

// Identity's reading of Tailscale.
const (
	// statusMaxAge is how long a reading of Tailscale's devices is used.
	statusMaxAge = 30 * time.Second
	// missEvery is how often an address no device has may have Tailscale
	// read again: a device that just joined the tailnet.
	missEvery = 5 * time.Second
	maxMisses = 256
)

// identity tells requests' devices from their addresses.
type identity struct {
	read func(ctx context.Context) (tailnet.Status, error)
	// local reports whether an address is on a network of one of this
	// computer's interfaces other than Tailscale's.
	local func(addr netip.Addr, self tailnet.Device) bool

	mu     sync.Mutex
	st     tailnet.Status
	at     time.Time
	misses map[netip.Addr]time.Time
}

func newIdentity(read func(ctx context.Context) (tailnet.Status, error)) *identity {
	return &identity{read: read, local: onOtherNetwork, misses: map[netip.Addr]time.Time{}}
}

// store keeps st, a fresh reading of Tailscale.
func (id *identity) store(st tailnet.Status) {
	id.mu.Lock()
	id.st, id.at = st, time.Now()
	id.mu.Unlock()
}

// of returns who addr is.
func (id *identity) of(ctx context.Context, addr netip.Addr) visitor {
	addr = addr.Unmap()
	st := id.status(ctx, false)
	v := judge(st, addr)
	if v.Refused == RefusedUnknown && id.miss(addr) {
		st = id.status(ctx, true)
		v = judge(st, addr)
	}
	if v.Refused == "" && id.local(addr, st.Self) {
		v = visitor{Computer: v.Computer, Refused: RefusedUnknown}
	}
	return v
}

// status returns Tailscale's status, read again when fresh is set or the
// last reading is older than statusMaxAge.
func (id *identity) status(ctx context.Context, fresh bool) tailnet.Status {
	id.mu.Lock()
	st, at := id.st, id.at
	id.mu.Unlock()
	if !fresh && !at.IsZero() && time.Since(at) < statusMaxAge {
		return st
	}
	st, err := id.read(ctx)
	if err != nil {
		return tailnet.Status{}
	}
	id.store(st)
	return st
}

// miss reports whether an address no device has may have Tailscale read
// again now.
func (id *identity) miss(addr netip.Addr) bool {
	id.mu.Lock()
	defer id.mu.Unlock()
	now := time.Now()
	if last, ok := id.misses[addr]; ok && now.Sub(last) < missEvery {
		return false
	}
	if len(id.misses) >= maxMisses {
		clear(id.misses)
	}
	id.misses[addr] = now
	return true
}

// judge says who addr is in st.
func judge(st tailnet.Status, addr netip.Addr) visitor {
	v := visitor{Computer: st.Self.Name}
	switch d, ok := st.Device(addr.String()); {
	case !st.Running() || st.Self.UserID == 0 || st.Self.Tagged():
		v.Refused = RefusedNoOwner
	case st.Self.Has(addr):
		v.Refused = RefusedSelf
	case !ok:
		v.Refused = RefusedUnknown
	case d.Tagged():
		v.Device, v.Refused = d, RefusedTagged
	case d.UserID != st.Self.UserID:
		v.Device, v.Refused = d, RefusedOtherUser
	default:
		v.Device = d
	}
	return v
}

// onOtherNetwork reports whether addr is on the network of an interface of
// this computer other than Tailscale's (the one with self's addresses), as
// on a local network that uses Tailscale's addresses too. It counts as on
// one when the interfaces cannot be read.
func onOtherNetwork(addr netip.Addr, self tailnet.Device) bool {
	ifs, err := net.Interfaces()
	if err != nil {
		return true
	}
	for _, ifc := range ifs {
		as, err := ifc.Addrs()
		if err != nil {
			return true
		}
		var nets []netip.Prefix
		tailscale := false
		for _, a := range as {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP)
			if !ok {
				continue
			}
			ones, bits := ipn.Mask.Size()
			ip = ip.Unmap()
			if ip.Is4() && bits == 128 {
				ones -= 96
			}
			tailscale = tailscale || self.Has(ip)
			if p, err := ip.Prefix(ones); err == nil {
				nets = append(nets, p)
			}
		}
		if tailscale {
			continue
		}
		for _, p := range nets {
			if p.Contains(addr) {
				return true
			}
		}
	}
	return false
}
