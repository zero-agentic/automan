package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
)

// Every bundled MingCute icon, of the free set and of Pro, is one the app
// shows: the folders hold the icons in use and no others
// (icons/mingcute/README.md).
func TestBundledIconsAreUsed(t *testing.T) {
	var names []string
	for _, dir := range []string{"", "pro/"} {
		files, err := mingcuteSVGs.ReadDir(strings.TrimSuffix("icons/mingcute/"+dir, "/"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !f.IsDir() {
				names = append(names, dir+strings.TrimSuffix(f.Name(), ".svg"))
			}
		}
	}
	srcs, _ := filepath.Glob("*.go")
	var code strings.Builder
	for _, src := range srcs {
		if strings.HasSuffix(src, "_test.go") {
			continue
		}
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		code.Write(b)
	}
	for _, name := range names {
		if !strings.Contains(code.String(), `mingcute("`+name+`")`) {
			t.Errorf("icons/mingcute/%s.svg is bundled but not shown: remove it", name)
		}
	}
}

// Every provider Automan lists has its logo, but Rapid-MLX, which has no
// vector one, and every bundled logo is a provider's
// (icons/providers/README.md).
func TestProviderLogos(t *testing.T) {
	for _, s := range providers.Services() {
		if !s.Custom && s.ID != "rapid-mlx" && providerLogos[s.ID] == nil {
			t.Errorf("%s has no logo", s.ID)
		}
	}
	files, err := providerSVGs.ReadDir("icons/providers")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("icons.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if name := strings.TrimSuffix(f.Name(), ".svg"); !strings.Contains(string(b), `"`+name+`"`) {
			t.Errorf("icons/providers/%s is bundled but not shown: remove it", f.Name())
		}
	}
}
