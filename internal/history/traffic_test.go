package history

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

// Routes outlive the phone's settings until their setting is put back.
func TestTrafficRoutes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(dir, filepath.Join(dir, "recordings"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTrafficRoute(ctx, TrafficRoute{DeviceID: "pixel", Prev: "10.0.0.8:3128", Port: 9277}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTrafficRoute(ctx, TrafficRoute{DeviceID: "pixel", Prev: "", Port: 9278}); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetDevice(ctx, "pixel"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(dir, filepath.Join(dir, "recordings"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.TrafficRoutes(ctx)
	if err != nil || !slices.Equal(got, []TrafficRoute{{DeviceID: "pixel", Prev: "", Port: 9278}}) {
		t.Fatalf("routes %v, %v", got, err)
	}
	if err := s.DeleteTrafficRoute(ctx, "pixel"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TrafficRoutes(ctx); len(got) != 0 {
		t.Fatalf("after delete: %v", got)
	}
}
