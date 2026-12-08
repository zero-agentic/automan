package gateway

import (
	"context"
	"errors"
	"slices"

	"github.com/zero-agentic/automan/internal/history"
)

// Groups and tags of phones (docs/notes/fleet-tasks.md, D6), kept in the
// history store. The gateway holds a copy for DeviceView and ResolveGroup;
// each change writes the store and reads the copy back.

// GroupView is a named set of phones; groups may overlap.
type GroupView struct {
	ID, Name string
	Members  []string // device ids, sorted
}

// Errors of groups and tags.
var (
	ErrGroupName     = history.ErrGroupName
	ErrGroupTaken    = history.ErrGroupTaken
	ErrTooManyGroups = history.ErrTooManyGroups
	ErrUnknownGroup  = history.ErrUnknownGroup
	ErrTag           = history.ErrTag
	ErrTooManyTags   = history.ErrTooManyTags
	// ErrNoHistory: the gateway keeps no history store (no DataDir), so
	// it keeps no groups or tags.
	ErrNoHistory = errors.New("Automan keeps no history here")
)

// Groups returns the groups, by name.
func (g *Gateway) Groups() []GroupView {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]GroupView, 0, len(g.groups))
	for _, x := range g.groups {
		out = append(out, GroupView{ID: x.ID, Name: x.Name, Members: slices.Clone(x.Members)})
	}
	return out
}

// SaveGroup creates a group when id is "", or renames one, and returns it.
func (g *Gateway) SaveGroup(ctx context.Context, id, name string) (GroupView, error) {
	var saved history.Group
	err := g.changeGroups(ctx, func(st *history.Store) (err error) {
		saved, err = st.SaveGroup(ctx, id, name)
		return err
	})
	return GroupView{ID: saved.ID, Name: saved.Name, Members: saved.Members}, err
}

// DeleteGroup deletes a group; its phones stay.
func (g *Gateway) DeleteGroup(ctx context.Context, id string) error {
	return g.changeGroups(ctx, func(st *history.Store) error { return st.DeleteGroup(ctx, id) })
}

// AddMembers adds listed phones to a group. It returns ErrUnknownDevice for
// a phone the gateway does not list.
func (g *Gateway) AddMembers(ctx context.Context, id string, devices []string) error {
	if err := g.listed(devices); err != nil {
		return err
	}
	return g.changeGroups(ctx, func(st *history.Store) error { return st.AddMembers(ctx, id, devices) })
}

// RemoveMembers takes phones out of a group.
func (g *Gateway) RemoveMembers(ctx context.Context, id string, devices []string) error {
	return g.changeGroups(ctx, func(st *history.Store) error { return st.RemoveMembers(ctx, id, devices) })
}

// Tags returns the tags of every phone that has some, by device id.
func (g *Gateway) Tags() map[string][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string][]string, len(g.tags))
	for d, ts := range g.tags {
		out[d] = slices.Clone(ts)
	}
	return out
}

// SetTags replaces a listed phone's tags. It returns ErrUnknownDevice for
// a phone the gateway does not list.
func (g *Gateway) SetTags(ctx context.Context, deviceID string, tags []string) error {
	if err := g.listed([]string{deviceID}); err != nil {
		return err
	}
	return g.changeGroups(ctx, func(st *history.Store) error { return st.SetTags(ctx, deviceID, tags) })
}

// ResolveGroup returns the phones of a group, as a task that targets it
// starts: a phone added later joins only when the task adds it.
func (g *Gateway) ResolveGroup(id string) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range g.groups {
		if x.ID == id {
			return slices.Clone(x.Members), nil
		}
	}
	return nil, ErrUnknownGroup
}

// listed returns ErrUnknownDevice unless the gateway lists every device.
func (g *Gateway) listed(devices []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, d := range devices {
		if g.devices[d] == nil {
			return ErrUnknownDevice
		}
	}
	return nil
}

// changeGroups runs change on the store and reads the groups and tags back.
func (g *Gateway) changeGroups(ctx context.Context, change func(*history.Store) error) error {
	if g.store == nil {
		return ErrNoHistory
	}
	g.groupsMu.Lock()
	defer g.groupsMu.Unlock()
	if err := change(g.store); err != nil {
		return err
	}
	err := g.loadGroups(ctx)
	g.emit(Event{Kind: EventDevices})
	return err
}

// loadGroups reads the groups and tags from the store.
func (g *Gateway) loadGroups(ctx context.Context) error {
	groups, err := g.store.Groups(ctx)
	if err != nil {
		return err
	}
	tags, err := g.store.Tags(ctx)
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.groups, g.tags = groups, tags
	// A phone removed a moment ago may still be in the store: its delete
	// is queued (RemoveDevice).
	for id := range g.removed {
		g.dropLabelsLocked(id)
	}
	g.mu.Unlock()
	return nil
}

// dropLabelsLocked forgets a removed phone's memberships and tags; the
// store deletes them with SetDeviceRemoved. The caller holds g.mu.
func (g *Gateway) dropLabelsLocked(id string) {
	delete(g.tags, id)
	for i := range g.groups {
		g.groups[i].Members = slices.DeleteFunc(slices.Clone(g.groups[i].Members), func(d string) bool { return d == id })
	}
}

// groupsOfLocked returns the ids of the groups the phone is in. The caller
// holds g.mu.
func (g *Gateway) groupsOfLocked(id string) []string {
	var out []string
	for _, x := range g.groups {
		if slices.Contains(x.Members, id) {
			out = append(out, x.ID)
		}
	}
	return out
}
