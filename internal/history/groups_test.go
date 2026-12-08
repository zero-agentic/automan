package history

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// Groups keep their names unique and within limits, and their members.
func TestGroups(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	work, err := s.SaveGroup(ctx, "", " Work ")
	if err != nil || work.ID == "" || work.Name != "Work" {
		t.Fatalf("save: %+v, %v", work, err)
	}
	for name, want := range map[string]error{
		"":                      ErrGroupName,
		"   ":                   ErrGroupName,
		strings.Repeat("a", 41): ErrGroupName,
		"WORK":                  ErrGroupTaken,
	} {
		if _, err := s.SaveGroup(ctx, "", name); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", name, err, want)
		}
	}
	long, err := s.SaveGroup(ctx, "", strings.Repeat("手", 40))
	if err != nil {
		t.Fatalf("40 characters: %v", err)
	}
	if err := s.AddMembers(ctx, work.ID, []string{"pixel", "iphone", "pixel"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMembers(ctx, long.ID, []string{"pixel"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMembers(ctx, work.ID, []string{"iphone"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMembers(ctx, "g_none", []string{"pixel"}); !errors.Is(err, ErrUnknownGroup) {
		t.Errorf("unknown group: %v", err)
	}
	renamed, err := s.SaveGroup(ctx, work.ID, "Office")
	if err != nil || renamed.Name != "Office" || !slices.Equal(renamed.Members, []string{"pixel"}) || !renamed.Created.Equal(work.Created.Truncate(1e6)) {
		t.Fatalf("rename: %+v, %v", renamed, err)
	}
	if _, err := s.SaveGroup(ctx, "g_none", "Home"); !errors.Is(err, ErrUnknownGroup) {
		t.Errorf("rename unknown: %v", err)
	}
	gs, err := s.Groups(ctx)
	if err != nil || len(gs) != 2 || gs[0].Name != "Office" || !slices.Equal(gs[0].Members, []string{"pixel"}) || !slices.Equal(gs[1].Members, []string{"pixel"}) {
		t.Fatalf("groups: %+v, %v", gs, err)
	}
	if err := s.DeleteGroup(ctx, work.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteGroup(ctx, work.ID); !errors.Is(err, ErrUnknownGroup) {
		t.Errorf("delete again: %v", err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM device_group_members WHERE group_id = ?`, work.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("members of a deleted group: %d, %v", n, err)
	}
	for i := len(gs) - 1; i < MaxGroups; i++ {
		if _, err := s.SaveGroup(ctx, "", fmt.Sprintf("Group %d", i)); err != nil {
			t.Fatalf("group %d: %v", i, err)
		}
	}
	if _, err := s.SaveGroup(ctx, "", "One more"); !errors.Is(err, ErrTooManyGroups) {
		t.Errorf("group %d: %v", MaxGroups+1, err)
	}
}

// Tags are trimmed, counted once whatever their case, and within limits.
func TestTags(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.SetTags(ctx, "pixel", []string{" test ", "Test", "android"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTags(ctx, "iphone", []string{"ios"}); err != nil {
		t.Fatal(err)
	}
	tags, err := s.Tags(ctx)
	if err != nil || !maps.EqualFunc(tags, map[string][]string{"pixel": {"android", "test"}, "iphone": {"ios"}}, slices.Equal) {
		t.Fatalf("tags: %v, %v", tags, err)
	}
	many := make([]string, MaxTags+1)
	for i := range many {
		many[i] = fmt.Sprint("t", i)
	}
	if err := s.SetTags(ctx, "pixel", many); !errors.Is(err, ErrTooManyTags) {
		t.Errorf("%d tags: %v", len(many), err)
	}
	if err := s.SetTags(ctx, "pixel", many[:MaxTags]); err != nil {
		t.Errorf("%d tags: %v", MaxTags, err)
	}
	for _, bad := range []string{"", " ", strings.Repeat("x", MaxTag+1)} {
		if err := s.SetTags(ctx, "pixel", []string{"ok", bad}); !errors.Is(err, ErrTag) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := s.SetTags(ctx, "pixel", nil); err != nil {
		t.Fatal(err)
	}
	if tags, _ := s.Tags(ctx); len(tags["pixel"]) != 0 {
		t.Errorf("cleared: %v", tags)
	}
}

// Removing a phone deletes its memberships and tags, and no other phone's.
func TestRemovingAPhoneDropsItsGroupsAndTags(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	g, err := s.SaveGroup(ctx, "", "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMembers(ctx, g.ID, []string{"pixel", "iphone"}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"pixel", "iphone"} {
		if err := s.SetTags(ctx, d, []string{"test"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetDeviceRemoved(ctx, "pixel", true); err != nil {
		t.Fatal(err)
	}
	gs, _ := s.Groups(ctx)
	tags, _ := s.Tags(ctx)
	if len(gs) != 1 || !slices.Equal(gs[0].Members, []string{"iphone"}) || tags["pixel"] != nil || tags["iphone"] == nil {
		t.Fatalf("groups %+v, tags %v", gs, tags)
	}
}
