// The direction of imports between the rpa packages (design.md §3.1).

package rpa

import (
	"errors"
	"go/build"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	org = "github.com/zero-agentic/"
	own = org + "automan/"
)

// layers are the packages under internal/rpa and the packages of the module and of
// harness each may import.
var layers = map[string][]string{
	"spec":   {"internal/policy"},
	"lint":   {"internal/rpa/spec", "internal/screen"},
	"edit":   {"internal/rpa/spec"},
	"store":  {"internal/rpa/spec"},
	"engine": {"internal/rpa/spec", "internal/rpa/lint", "internal/screen", "internal/policy"},
	"ext": {"internal/rpa/spec", "internal/rpa/lint", "internal/rpa/edit", "internal/rpa/store", "internal/rpa/engine",
		"harness/extensions", "harness/agent", "harness/ai", "internal/policy", "internal/screen"},
}

// thirdParty are the imports from outside the standard library and the module.
var thirdParty = map[string][]string{
	"spec": {"go.yaml.in/yaml/v3"},
}

func TestImports(t *testing.T) {
	seen := map[string]bool{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == "." {
			return err
		}
		if d.Name() == "testdata" {
			return filepath.SkipDir
		}
		pkg, err := build.ImportDir(path, 0)
		if _, ok := errors.AsType[*build.NoGoError](err); ok {
			return nil
		}
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(path)
		allowed, ok := layers[dir]
		if !ok {
			t.Errorf("%s is not in layers", dir)
			return nil
		}
		seen[dir] = true
		check := func(imports, allowed []string) {
			for _, p := range imports {
				if first, _, _ := strings.Cut(p, "/"); !strings.Contains(first, ".") {
					continue
				}
				if rest, ours := strings.CutPrefix(p, org); ours && slices.Contains(allowed, strings.TrimPrefix(rest, "automan/")) {
					continue
				}
				if !slices.Contains(thirdParty[dir], p) {
					t.Errorf("%s imports %s", dir, p)
				}
			}
		}
		check(pkg.Imports, allowed)
		check(pkg.TestImports, allowed)
		check(pkg.XTestImports, append(slices.Clone(allowed), "internal/rpa/"+dir))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range layers {
		if !seen[dir] {
			t.Errorf("layers lists %s, which is no package", dir)
		}
	}
}

// The gateway enforces policy for every caller and knows nothing of RPA.
func TestGatewayImportsNoRPA(t *testing.T) {
	err := filepath.WalkDir(filepath.Join("..", "gateway"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if d.Name() == "testdata" {
			return filepath.SkipDir
		}
		pkg, err := build.ImportDir(path, 0)
		if _, ok := errors.AsType[*build.NoGoError](err); ok {
			return nil
		}
		if err != nil {
			return err
		}
		for _, p := range slices.Concat(pkg.Imports, pkg.TestImports, pkg.XTestImports) {
			if strings.HasPrefix(p, own+"internal/rpa") {
				t.Errorf("%s imports %s", filepath.ToSlash(path), p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
