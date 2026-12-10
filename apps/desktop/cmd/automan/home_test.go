package main

import (
	"testing"

	"github.com/zero-agentic/automan/internal/api"
)

// --fake runs beside the real Automan: its own lock, socket and token.
func TestFakeHomeApart(t *testing.T) {
	h := runningDirs(t)
	fake := h.Fake()
	if err := fake.Ensure(); err != nil {
		t.Fatal(err)
	}
	real, err := api.Listen(h.Socket(), h.Lock())
	if err != nil {
		t.Fatal(err)
	}
	defer real.Close()
	beside, err := api.Listen(fake.Socket(), fake.Lock())
	if err != nil {
		t.Fatalf("the fake gateway beside the real one: %v", err)
	}
	defer beside.Close()
	a, err := api.EnsureToken(h.AgentToken())
	if err != nil {
		t.Fatal(err)
	}
	b, err := api.EnsureToken(fake.AgentToken())
	if err != nil || a == b {
		t.Fatalf("tokens %q and %q, %v", a, b, err)
	}
}
