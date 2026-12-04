// Command genservices writes ServicesJSON into the phone apps, which read
// the services Settings offers from it: `go generate
// ./internal/operator/genservices`. The package's tests fail when a file is
// out of date.
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

//go:generate go run .

func main() {
	// go generate runs in internal/operator/genservices.
	root := filepath.Join("..", "..", "..")
	for _, f := range ServicesFiles {
		path := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(path, ServicesJSON(), 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "genservices:", err)
	os.Exit(1)
}
