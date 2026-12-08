package dataset

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var errBoom = errors.New("boom")

// files is every file of the folder with its bytes.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(data)
	}
	return out
}

// failing makes every write to a path ending in suffix fail.
func failing(s *Store, suffix string) {
	s.write = func(path string, data []byte) error {
		if strings.HasSuffix(path, suffix) {
			return errBoom
		}
		return writeFile(path, data)
	}
}

// A save that fails leaves the dataset as it was; the same save then works.
func TestSaveThatFailsChangesNothing(t *testing.T) {
	for _, created := range []bool{false, true} {
		s := Open(t.TempDir())
		tb := saved(t, s, "Leads")
		next, _ := tb.SetCell(0, 1, "Paris")
		if created {
			next.ID, next.Name = "", "Other"
		}
		before := files(t, s.dir)
		failing(s, ".json")
		if _, err := s.Save(next); !errors.Is(err, errBoom) {
			t.Fatalf("created %v: error %v", created, err)
		}
		if got := files(t, s.dir); !reflect.DeepEqual(got, before) {
			t.Errorf("created %v: files changed:\n%q\nwere\n%q", created, got, before)
		}
		s.write = writeFile
		if _, err := s.Save(next); err != nil {
			t.Errorf("created %v: the save again: %v", created, err)
		}
	}
}

// List reads each file up to its cells, so the window's refresh and every
// save cost no more than the headers.
func TestListReadsOnlyTheHeaders(t *testing.T) {
	s := Open(t.TempDir())
	tb := saved(t, s, "Leads")
	torn := `{"name":"Torn","columns":[{"name":"A"}],"rows":3,"updated":"2026-12-02T00:00:00Z","cells":[["x"],[`
	if err := os.WriteFile(filepath.Join(s.dir, "00000000000000aa.json"), []byte(torn), 0o600); err != nil {
		t.Fatal(err)
	}
	list, problems := s.List()
	if len(problems) != 0 || len(list) != 2 || list[1].Name != "Torn" || list[1].Rows != 3 || list[0].ID != tb.ID || list[0].Rows != 2 {
		t.Errorf("list %+v, problems %v", list, problems)
	}
	if _, err := s.Get("00000000000000aa"); err == nil {
		t.Error("Get reads the torn cells")
	}
}
