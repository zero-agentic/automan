package fakeapi

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/gateway"
)

// fakeGroup is a group of phones as the gateway keeps it.
type fakeGroup struct {
	id, name string
	members  []string
}

func (g *fakeGroup) view() gateway.GroupView {
	return gateway.GroupView{ID: g.id, Name: g.name, Members: slices.Sorted(slices.Values(g.members))}
}

// Groups returns the groups, by name.
func (a *API) Groups() []gateway.GroupView {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]gateway.GroupView, 0, len(a.groups))
	for _, g := range a.groups {
		out = append(out, g.view())
	}
	slices.SortFunc(out, func(x, y gateway.GroupView) int { return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out
}

// SaveGroup creates a group (id "") or renames one; names are unique, in
// any case.
func (a *API) SaveGroup(_ context.Context, id, name string) (gateway.GroupView, error) {
	name = strings.TrimSpace(name)
	a.mu.Lock()
	if name == "" {
		a.mu.Unlock()
		return gateway.GroupView{}, gateway.ErrGroupName
	}
	var g *fakeGroup
	for _, x := range a.groups {
		if strings.EqualFold(x.name, name) && x.id != id {
			a.mu.Unlock()
			return gateway.GroupView{}, gateway.ErrGroupTaken
		}
		if x.id == id {
			g = x
		}
	}
	switch {
	case id == "":
		a.nextID++
		g = &fakeGroup{id: fmt.Sprintf("g%d", a.nextID)}
		a.groups = append(a.groups, g)
	case g == nil:
		a.mu.Unlock()
		return gateway.GroupView{}, gateway.ErrUnknownGroup
	}
	g.name = name
	v := g.view()
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices})
	return v, nil
}

// DeleteGroup deletes a group; its phones stay.
func (a *API) DeleteGroup(_ context.Context, id string) error {
	return a.changeGroup(id, func(*fakeGroup) {
		a.groups = slices.DeleteFunc(a.groups, func(g *fakeGroup) bool { return g.id == id })
	})
}

// AddMembers adds phones to a group.
func (a *API) AddMembers(_ context.Context, id string, devices []string) error {
	return a.changeGroup(id, func(g *fakeGroup) {
		for _, d := range devices {
			if !slices.Contains(g.members, d) {
				g.members = append(g.members, d)
			}
		}
	})
}

// RemoveMembers takes phones out of a group.
func (a *API) RemoveMembers(_ context.Context, id string, devices []string) error {
	return a.changeGroup(id, func(g *fakeGroup) {
		g.members = slices.DeleteFunc(g.members, func(d string) bool { return slices.Contains(devices, d) })
	})
}

func (a *API) changeGroup(id string, change func(*fakeGroup)) error {
	a.mu.Lock()
	i := slices.IndexFunc(a.groups, func(g *fakeGroup) bool { return g.id == id })
	if i < 0 {
		a.mu.Unlock()
		return gateway.ErrUnknownGroup
	}
	change(a.groups[i])
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices})
	return nil
}

// Tags returns each tagged phone's tags.
func (a *API) Tags() map[string][]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string][]string, len(a.tags))
	for id, t := range a.tags {
		out[id] = slices.Clone(t)
	}
	return out
}

// SetTags replaces a phone's tags.
func (a *API) SetTags(_ context.Context, deviceID string, tags []string) error {
	a.mu.Lock()
	if a.device(deviceID) == nil {
		a.mu.Unlock()
		return gateway.ErrUnknownDevice
	}
	if a.tags == nil {
		a.tags = map[string][]string{}
	}
	var keep []string
	for _, t := range tags {
		if t = strings.TrimSpace(t); t == "" {
			a.mu.Unlock()
			return gateway.ErrTag
		}
		if !slices.ContainsFunc(keep, func(k string) bool { return strings.EqualFold(k, t) }) {
			keep = append(keep, t)
		}
	}
	slices.SortFunc(keep, func(x, y string) int { return cmp.Compare(strings.ToLower(x), strings.ToLower(y)) })
	a.tags[deviceID] = keep
	a.mu.Unlock()
	a.emit(gateway.Event{Kind: gateway.EventDevices, DeviceID: deviceID})
	return nil
}

// ResolveGroup returns a group's phones.
func (a *API) ResolveGroup(id string) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, g := range a.groups {
		if g.id == id {
			return slices.Sorted(slices.Values(g.members)), nil
		}
	}
	return nil, gateway.ErrUnknownGroup
}

// groupsOf are the groups a phone is in, and its tags, for its view.
func (a *API) groupsOf(id string) (groups, tags []string) {
	for _, g := range a.groups {
		if slices.Contains(g.members, id) {
			groups = append(groups, g.id)
		}
	}
	return groups, slices.Clone(a.tags[id])
}
