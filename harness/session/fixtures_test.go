package session

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/golden"
)

// Files the operator wrote read back the same: what Load rebuilds, the
// Outline the person follows and the Brief of the index.
func TestFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("testdata", "fixtures", "*.jsonl"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		t.Run(name, func(t *testing.T) {
			l, err := Load(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			l.Path = ""
			o, err := ReadOutline(path, providers.Normalize)
			if err != nil {
				t.Fatal(err)
			}
			o.Path = ""
			b, err := Peek(path)
			if err != nil {
				t.Fatal(err)
			}
			b.Path = ""
			for kind, v := range map[string]any{"load": l, "outline": o, "peek": b} {
				data, err := json.MarshalIndent(v, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				golden.Compare(t, filepath.Join("testdata", "fixtures", name+"."+kind+".json"), string(data)+"\n")
			}
		})
	}
}
