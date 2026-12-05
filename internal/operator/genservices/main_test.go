package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestServicesFiles(t *testing.T) {
	want := ServicesJSON()
	for _, f := range ServicesFiles {
		got, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date: run go generate ./internal/operator/genservices", f)
		}
	}
}

// Each model carries its thinking levels and window as the apps read them:
// Opus 5.5 thinks at low at the least.
func TestModelCapabilities(t *testing.T) {
	var f struct {
		Services []struct {
			ID     string `json:"id"`
			Models []struct {
				ID            string   `json:"id"`
				Levels        []string `json:"levels"`
				ContextWindow int      `json:"context_window"`
			} `json:"models"`
		} `json:"services"`
	}
	if err := json.Unmarshal(ServicesJSON(), &f); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.Services {
		for _, m := range s.Models {
			if s.ID == "anthropic" && m.ID == "claude-opus-5-5" {
				if !slices.Equal(m.Levels, []string{"low", "medium", "high", "xhigh", "max"}) || m.ContextWindow != 1_000_000 {
					t.Errorf("%+v", m)
				}
				return
			}
		}
	}
	t.Error("no Claude Opus 5.5")
}
