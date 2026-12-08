package gateway

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// deviceView is the phone's row of the sidebar.
func deviceView(g *Gateway, id string) DeviceView {
	for _, d := range g.Devices() {
		if d.Info.ID == id {
			return d
		}
	}
	return DeviceView{}
}

// Groups and tags show on the phones' rows and resolve to their members;
// removing a phone takes it out of them, in memory and in the store, and
// they are there again after a restart.
func TestGroupsAndTags(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	p, _, _ := newTwoPhones()
	g := twoPhones(t, dir, p)
	waitIDs(t, g, "mi", "pixel")
	work, err := g.SaveGroup(ctx, "", "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.AddMembers(ctx, work.ID, []string{"mi", "pixel"}); err != nil {
		t.Fatal(err)
	}
	if err := g.AddMembers(ctx, work.ID, []string{"ghost"}); !errors.Is(err, ErrUnknownDevice) {
		t.Errorf("an unknown phone: %v", err)
	}
	for _, id := range []string{"mi", "pixel"} {
		if err := g.SetTags(ctx, id, []string{"test"}); err != nil {
			t.Fatal(err)
		}
	}
	if v := deviceView(g, "mi"); !slices.Equal(v.Groups, []string{work.ID}) || !slices.Equal(v.Tags, []string{"test"}) {
		t.Fatalf("mi: groups %v tags %v", v.Groups, v.Tags)
	}
	if m, err := g.ResolveGroup(work.ID); err != nil || !slices.Equal(m, []string{"mi", "pixel"}) {
		t.Fatalf("resolve: %v, %v", m, err)
	}
	if _, err := g.ResolveGroup("g_none"); !errors.Is(err, ErrUnknownGroup) {
		t.Errorf("an unknown group: %v", err)
	}

	if err := g.RemoveDevice(ctx, "mi", RemoveOptions{}); err != nil {
		t.Fatal(err)
	}
	if m, _ := g.ResolveGroup(work.ID); !slices.Equal(m, []string{"pixel"}) {
		t.Errorf("after removing mi: %v", m)
	}
	if _, ok := g.Tags()["mi"]; ok {
		t.Error("mi keeps its tags")
	}
	g.Flush()
	gs, _ := g.store.Groups(ctx)
	tags, _ := g.store.Tags(ctx)
	if len(gs) != 1 || !slices.Equal(gs[0].Members, []string{"pixel"}) || tags["mi"] != nil || tags["pixel"] == nil {
		t.Fatalf("store: groups %+v, tags %v", gs, tags)
	}
	g.Close()

	again := twoPhones(t, dir, p)
	if m, err := again.ResolveGroup(work.ID); err != nil || !slices.Equal(m, []string{"pixel"}) {
		t.Errorf("after a restart: %v, %v", m, err)
	}
	if tags := again.Tags(); !slices.Equal(tags["pixel"], []string{"test"}) {
		t.Errorf("tags after a restart: %v", tags)
	}
}
