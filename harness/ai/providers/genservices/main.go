// Command genservices writes providers.ServicesJSON into the phone apps,
// which read the services Settings offers from it: `go generate
// ./harness/ai/providers`. The package's tests fail when a file is out
// of date.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/zero-agentic/automan/harness/ai/providers"
)

func main() {
	// go generate runs in harness/ai/providers.
	root := filepath.Join("..", "..", "..")
	for _, f := range providers.ServicesFiles {
		path := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(path, providers.ServicesJSON(), 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "genservices:", err)
	os.Exit(1)
}
