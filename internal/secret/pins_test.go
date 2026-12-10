package secret

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPINs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "phones", "pins.json")
	p := OpenPINs(path)
	ctx := context.Background()
	if _, err := p.Get(ctx, "pixel"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no file: %v", err)
	}
	if err := p.Save("pixel", "4711"); err != nil {
		t.Fatal(err)
	}
	if err := p.Save("iphone", "123456"); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete("iphone"); err != nil {
		t.Fatal(err)
	}
	if got, err := OpenPINs(path).Get(ctx, "pixel"); err != nil || got != "4711" || p.Has("iphone") {
		t.Fatalf("pixel %q %v", got, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{\n  \"pixel\": \"4711\"\n}" {
		t.Errorf("file %q", b)
	}
}
