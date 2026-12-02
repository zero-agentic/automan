package dataset

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/internal/secret"
)

var errBoom = errors.New("boom")

// flaky is a keychain in memory that knows which accounts it holds, counts
// the questions about them, and fails a Save or a Delete when told to.
type flaky struct {
	*secret.Memory
	mu                 sync.Mutex
	held               map[string]bool
	has                int
	saveErr, deleteErr error
}

func newFlaky() *flaky { return &flaky{Memory: &secret.Memory{}, held: map[string]bool{}} }

func (f *flaky) Has(account string) bool {
	f.mu.Lock()
	f.has++
	f.mu.Unlock()
	return f.Memory.Has(account)
}

func (f *flaky) Save(account, text string) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.mu.Lock()
	f.held[account] = true
	f.mu.Unlock()
	return f.Memory.Save(account, text)
}

func (f *flaky) Delete(account string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.mu.Lock()
	delete(f.held, account)
	f.mu.Unlock()
	return f.Memory.Delete(account)
}

func (f *flaky) accounts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for a := range f.held {
		out = append(out, a)
	}
	slices.Sort(out)
	return out
}

// files is every file of the folder with its bytes.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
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

// A save that fails at any step leaves the dataset, its blob and its key as
// they were, and nothing of the new ones; the same save then works.
func TestSaveThatFailsChangesNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		created bool
		fail    func(s *Store, keys *flaky)
	}{
		{"the key", false, func(_ *Store, keys *flaky) { keys.saveErr = errBoom }},
		{"the blob", false, func(s *Store, _ *flaky) { failing(s, ".secret") }},
		{"the file", false, func(s *Store, _ *flaky) { failing(s, ".json") }},
		{"the key of a new dataset", true, func(_ *Store, keys *flaky) { keys.saveErr = errBoom }},
		{"the blob of a new dataset", true, func(s *Store, _ *flaky) { failing(s, ".secret") }},
		{"the file of a new dataset", true, func(s *Store, _ *flaky) { failing(s, ".json") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keys := newFlaky()
			s := Open(t.TempDir(), keys)
			tb := savedSecrets(t, s)
			// A replacement of the secrets that were not opened: the case that took a new key.
			next := imported(t)
			next.Info = tb.Info
			next, _ = next.SetSecret(0, 1, "replaced")
			if tc.created {
				next.ID, next.Name = "", "Other"
			}
			before, held := files(t, s.dir), keys.accounts()
			tc.fail(s, keys)
			if _, err := s.Save(next); !errors.Is(err, errBoom) {
				t.Fatalf("error %v", err)
			}
			if got := files(t, s.dir); !reflect.DeepEqual(got, before) {
				t.Errorf("files changed:\n%q\nwere\n%q", got, before)
			}
			if got := keys.accounts(); !slices.Equal(got, held) {
				t.Errorf("keys %v, were %v", got, held)
			}
			s.write, keys.saveErr = writeFile, nil
			if got := values(t, s, tb.ID, "Password"); !slices.Equal(got, secretValues) {
				t.Errorf("values %q", got)
			}
			if _, err := s.Save(next); err != nil {
				t.Errorf("the save again: %v", err)
			}
		})
	}
}

// A seal a save left behind (a crash between its files and the switch) is
// taken away by the next save, key and all.
func TestSaveRemovesStaleSeals(t *testing.T) {
	keys := newFlaky()
	s := Open(t.TempDir(), keys)
	tb := savedSecrets(t, s)
	stale := keyAccount(tb.ID, "0123456789abcdef")
	keys.Save(stale, "k")
	staleBlob := s.blobPath(tb.ID, "0123456789abcdef")
	os.WriteFile(staleBlob, []byte("x"), 0o600)
	edited, _ := tb.SetCell(0, 2, "changed")
	if _, err := s.Save(edited); err != nil {
		t.Fatal(err)
	}
	if fileExists(staleBlob) || keys.Has(stale) {
		t.Errorf("the stale seal stays: blob %v", fileExists(staleBlob))
	}
	if got := values(t, s, tb.ID, "Password"); !slices.Equal(got, secretValues) {
		t.Errorf("values %q", got)
	}
}

// Delete takes the key away whatever became of the blob, and says when the
// keychain would not.
func TestDeleteRemovesTheKeyWithNoBlob(t *testing.T) {
	keys := newFlaky()
	s := Open(t.TempDir(), keys)
	tb := savedSecrets(t, s)
	os.Remove(s.blobPath(tb.ID, sealOf(t, s, tb.ID)))
	if err := s.Delete(tb.ID); err != nil {
		t.Fatal(err)
	}
	if got := keys.accounts(); len(got) != 0 {
		t.Errorf("keys stay: %v", got)
	}
	again := savedSecrets(t, s)
	keys.deleteErr = errBoom
	if err := s.Delete(again.ID); !errors.Is(err, errBoom) {
		t.Errorf("a keychain that fails: %v", err)
	}
	if _, err := s.Get(again.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the dataset stays: %v", err)
	}
}

// A dataset saved while its cells were being opened is not the one the key
// opens.
func TestUnlockRefusesADatasetSavedMeanwhile(t *testing.T) {
	keys := newFlaky()
	s := Open(t.TempDir(), keys)
	tb := savedSecrets(t, s)
	saving := false
	keys.Memory.Confirm = func(string) error {
		if saving {
			return nil
		}
		saving = true
		edited, _ := unlocked(t, s, tb.ID).SetSecret(0, 1, "changed!")
		_, err := s.Save(edited)
		return err
	}
	if _, err := s.Unlock(context.Background(), tb.ID, "test"); !errors.Is(err, ErrChanged) {
		t.Errorf("error %v", err)
	}
}

// List reads each file up to its cells and never asks the keychain, so the
// window's refresh and every save cost no more than the headers.
func TestListReadsOnlyTheHeaders(t *testing.T) {
	keys := newFlaky()
	s := Open(t.TempDir(), keys)
	tb := savedSecrets(t, s)
	torn := `{"name":"Torn","columns":[{"name":"A"}],"rows":3,"updated":"2026-12-02T00:00:00Z","cells":[["x"],[`
	if err := os.WriteFile(filepath.Join(s.dir, "00000000000000aa.json"), []byte(torn), 0o600); err != nil {
		t.Fatal(err)
	}
	keys.has = 0
	list, problems := s.List()
	if len(problems) != 0 || len(list) != 2 || list[1].Name != "Torn" || list[1].Rows != 3 || list[0].ID != tb.ID || list[0].Rows != 2 {
		t.Errorf("list %+v, problems %v", list, problems)
	}
	if keys.has != 0 {
		t.Errorf("List asked the keychain %d times", keys.has)
	}
	if _, err := s.Get("00000000000000aa"); err == nil {
		t.Error("Get reads the torn cells")
	}
}
