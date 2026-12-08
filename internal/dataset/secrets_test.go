package dataset

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/secret"
)

const csvWithSecrets = "Email,Password,Note\nli@x.test,hunter2,a\nbo@x.test,swordfish,b\n"

var secretValues = []string{"hunter2", "swordfish"}

// keyed is a store in a temporary folder over a keychain in memory.
func keyed(t *testing.T) (*Store, *secret.Memory) {
	t.Helper()
	mem := &secret.Memory{}
	return Open(t.TempDir(), mem), mem
}

// sealOf is the seal the dataset's file names; the blob and the key are
// under it.
func sealOf(t *testing.T, s *Store, id string) string {
	t.Helper()
	f, err := s.readFile(id)
	if err != nil || f.Seal == "" {
		t.Fatalf("seal of %s: %q, %v", id, f.Seal, err)
	}
	return f.Seal
}

// keyOf is the account of the dataset's key.
func keyOf(t *testing.T, s *Store, id string) string { return keyAccount(id, sealOf(t, s, id)) }

// imported is csvWithSecrets, named Leads, its columns that look secret
// secret.
func imported(t *testing.T) Table {
	t.Helper()
	return parseSecret(t, "Leads.csv", csvWithSecrets)
}

// savedSecrets keeps imported(t) and returns it as the store has it.
func savedSecrets(t *testing.T, s *Store) Table {
	t.Helper()
	info, err := s.Save(imported(t))
	if err != nil {
		t.Fatal(err)
	}
	tb, err := s.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

// unlocked is the dataset's table with its secrets.
func unlocked(t *testing.T, s *Store, id string) Table {
	t.Helper()
	x, err := s.Unlock(context.Background(), id, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Close)
	tb, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if tb, err = tb.WithSecrets(x); err != nil {
		t.Fatal(err)
	}
	return tb
}

// values are the texts of a secret column, row by row, as the store gives
// them back.
func values(t *testing.T, s *Store, id, column string) []string {
	t.Helper()
	x, err := s.Unlock(context.Background(), id, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	var out []string
	for row := 1; ; row++ {
		v, ok := x.Value(row, column)
		if !ok {
			return out
		}
		text := ""
		v.Open(func(p string) error { text = p; return nil })
		out = append(out, text)
	}
}

// What is in the files is the person's text cells and a sealed blob: not a
// value.
func TestSecretCellsAreSealed(t *testing.T) {
	s, _ := keyed(t)
	tb := savedSecrets(t, s)
	entries, _ := os.ReadDir(s.dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		data, _ := os.ReadFile(filepath.Join(s.dir, e.Name()))
		for _, v := range secretValues {
			if bytes.Contains(data, []byte(v)) {
				t.Errorf("%s holds %q", e.Name(), v)
			}
		}
	}
	want := []string{tb.ID + ".json", tb.ID + "." + sealOf(t, s, tb.ID) + ".secret"}
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("files %v, want %v", names, want)
	}
	if want := rows("Email|Password|Note", "li@x.test|"+Filled+"|a", "bo@x.test|"+Filled+"|b"); !reflect.DeepEqual(grid(tb), want) || tb.Locked {
		t.Errorf("table %q, locked %v", grid(tb), tb.Locked)
	}
	if got := values(t, s, tb.ID, "Password"); !slices.Equal(got, secretValues) {
		t.Errorf("unlocked: %q", got)
	}
}

func TestSealOpensOnlyForItsKeyAndDataset(t *testing.T) {
	const id, other = "0123456789abcdef", "fedcba9876543210"
	key := newKey()
	plain := []byte(`[["hunter2"]]`)
	blob, err := seal(id, key, plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(blob, []byte("hunter2")) {
		t.Fatal("the blob holds the value")
	}
	if got, err := unseal(id, key, blob); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("%q, %v", got, err)
	}
	changed := slices.Clone(blob)
	changed[len(changed)/2] ^= 1
	tests := []struct {
		name string
		id   string
		key  []byte
		blob []byte
	}{
		{"another key", id, newKey(), blob},
		{"another dataset's", other, key, blob},
		{"a byte changed", id, key, changed},
		{"cut short", id, key, blob[:5]},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := unseal(tc.id, tc.key, tc.blob); !errors.Is(err, ErrBlob) {
				t.Errorf("error %v", err)
			}
		})
	}
}

// A file that was changed does not open.
func TestUnlockRefusesADamagedBlob(t *testing.T) {
	s, _ := keyed(t)
	tb := savedSecrets(t, s)
	path := s.blobPath(tb.ID, sealOf(t, s, tb.ID))
	data, _ := os.ReadFile(path)
	data[len(data)-1] ^= 1
	os.WriteFile(path, data, 0o600)
	if _, err := s.Unlock(context.Background(), tb.ID, "test"); !errors.Is(err, ErrBlob) {
		t.Errorf("error %v", err)
	}
	os.Remove(path)
	if _, err := s.Unlock(context.Background(), tb.ID, "test"); !errors.Is(err, ErrBlob) {
		t.Errorf("a file that is gone: %v", err)
	}
}

// Opening the cells is the person's: when they do not confirm there is
// nothing to read.
func TestUnlockAsksThePerson(t *testing.T) {
	asked := ""
	mem := &secret.Memory{Confirm: func(reason string) error { asked = reason; return nil }}
	s := Open(t.TempDir(), mem)
	tb := savedSecrets(t, s)
	if asked != "" {
		t.Fatalf("saving asked: %q", asked)
	}
	if x, err := s.Unlock(context.Background(), tb.ID, "type Leads"); err != nil || asked != "type Leads" {
		t.Fatalf("%v, asked %q", err, asked)
	} else {
		x.Close()
	}
	mem.Confirm = func(string) error { return secret.ErrCancelled }
	x, err := s.Unlock(context.Background(), tb.ID, "type Leads")
	if !errors.Is(err, secret.ErrCancelled) || x != nil {
		t.Errorf("a person who cancels: %v, %v", x, err)
	}
	if _, err := s.Unlock(context.Background(), "0123456789abcdef", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a dataset that is not there: %v", err)
	}
	plain := saved(t, s, "Plain")
	if _, err := s.Unlock(context.Background(), plain.ID, "x"); !errors.Is(err, ErrNoSecrets) {
		t.Errorf("a dataset with no secret column: %v", err)
	}
}

func TestTableCloseZeroesItsSecrets(t *testing.T) {
	tb := imported(t)
	edited, err := tb.SetSecret(0, 1, "another-secret")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := edited.secrets.Value(1, tb.Columns[1].Name)
	tb.Close()
	got := ""
	v.Open(func(p string) error { got = p; return nil })
	if got != strings.Repeat("\x00", len("another-secret")) {
		t.Errorf("the value after Close: %q", got)
	}
	if _, err := edited.SetSecret(0, 1, "third-secret"); !errors.Is(err, ErrLocked) {
		t.Errorf("an edit after Close: %v", err)
	}
	Table{}.Close() // a table with no secrets
}

func TestSecretsCloseZeroesEveryCopy(t *testing.T) {
	s, _ := keyed(t)
	tb := savedSecrets(t, s)
	x, err := s.Unlock(context.Background(), tb.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := x.Value(1, "Password")
	edit, err := tb.WithSecrets(x)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := edit.InsertRow(0)
	if err != nil {
		t.Fatal(err)
	}
	x.Close()
	got := ""
	v.Open(func(p string) error { got = p; return nil })
	if got != strings.Repeat("\x00", len(secretValues[0])) {
		t.Errorf("the value after Close: %q", got)
	}
	if _, ok := x.Value(1, "Password"); ok {
		t.Error("Close left the value readable")
	}
	if _, err := moved.SetSecret(1, 1, "another"); !errors.Is(err, ErrLocked) {
		t.Errorf("an edit of a table whose secrets closed: %v", err)
	}
	if _, err := tb.WithSecrets(x); !errors.Is(err, ErrSecrets) {
		t.Errorf("closed secrets given back: %v", err)
	}
}

// Every way of changing the rows and columns of a table with secrets leaves
// each value on its row and column, once the table is saved.
func TestSecretEditsKeepTheValuesInPlace(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(Table) (Table, error)
		column string
		want   []string
	}{
		{"set a secret", func(t Table) (Table, error) { return t.SetSecret(0, 1, "new-pass") }, "Password", []string{"new-pass", "swordfish"}},
		{"empty a secret", func(t Table) (Table, error) { return t.SetSecret(1, 1, "") }, "Password", []string{"hunter2", ""}},
		{"insert a row", func(t Table) (Table, error) { return t.InsertRow(1) }, "Password", []string{"hunter2", "", "swordfish"}},
		{"delete a row", func(t Table) (Table, error) { return t.DeleteRow(0) }, "Password", []string{"swordfish"}},
		{"insert a text column before it", func(t Table) (Table, error) { return t.InsertColumn(0, "Name") }, "Password", secretValues},
		{"delete a text column", func(t Table) (Table, error) { return t.DeleteColumn(2) }, "Password", secretValues},
		{"edit a text cell", func(t Table) (Table, error) { return t.SetCell(0, 2, "changed") }, "Password", secretValues},
		{"rename the column", func(t Table) (Table, error) { return t.RenameColumn(1, "Pass") }, "Pass", secretValues},
		{"make another column secret", func(t Table) (Table, error) {
			t, _ = t.SetCell(0, 2, "alpha")
			t, _ = t.SetCell(1, 2, "bravo")
			return t.SetKind(2, KindSecret)
		}, "Note", []string{"alpha", "bravo"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := keyed(t)
			tb := unlocked(t, s, savedSecrets(t, s).ID)
			before := grid(tb)
			got, err := tc.edit(tb)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(grid(tb), before) || len(tb.secrets.cells) != len(tb.Cells) {
				t.Errorf("the edit changed the table it was called on")
			}
			if _, err := s.Save(got); err != nil {
				t.Fatal(err)
			}
			if vals := values(t, s, tb.ID, tc.column); !slices.Equal(vals, tc.want) {
				t.Errorf("values %q, want %q", vals, tc.want)
			}
			back, _ := s.Get(tb.ID)
			c := back.Index(tc.column)
			for r, row := range back.Cells {
				if row[c] != filled(tc.want[r]) {
					t.Errorf("row %d shows %q for %q", r+1, row[c], tc.want[r])
				}
			}
		})
	}
}

// A secret column's cells are not text: they are set with SetSecret, and
// only when they are unlocked.
func TestSecretEditsRefuse(t *testing.T) {
	s, _ := keyed(t)
	stored := savedSecrets(t, s)
	closed := unlocked(t, s, stored.ID)
	closed.secrets.Close()
	tests := []struct {
		name string
		edit func() (Table, error)
		want error
	}{
		{"set a secret cell as text", func() (Table, error) { return imported(t).SetCell(0, 1, "plain") }, ErrCellKind},
		{"set a text cell as a secret", func() (Table, error) { return imported(t).SetSecret(0, 0, "plain-text") }, ErrCellKind},
		{"a secret of 3 characters", func() (Table, error) { return imported(t).SetSecret(0, 1, "abc") }, ErrSecretShort},
		{"a secret of 4 characters", func() (Table, error) { return imported(t).SetSecret(0, 1, "abcd") }, nil},
		{"a secret past the rows", func() (Table, error) { return imported(t).SetSecret(2, 1, "abcdef") }, ErrIndex},
		{"a secret too long", func() (Table, error) { return imported(t).SetSecret(0, 1, strings.Repeat("x", MaxCell+1)) }, ErrCell},
		{"a column made secret with a short cell", func() (Table, error) { return imported(t).SetKind(2, KindSecret) }, ErrSecretShort},
		{"a secret set while locked", func() (Table, error) { return stored.SetSecret(0, 1, "abcdef") }, ErrLocked},
		{"a row inserted while locked", func() (Table, error) { return stored.InsertRow(0) }, ErrLocked},
		{"a row deleted while locked", func() (Table, error) { return stored.DeleteRow(0) }, ErrLocked},
		{"a secret column deleted while locked", func() (Table, error) { return stored.DeleteColumn(1) }, ErrLocked},
		{"a secret column made text while locked", func() (Table, error) { return stored.SetKind(1, KindText) }, ErrLocked},
		{"a secret set after the secrets closed", func() (Table, error) { return closed.SetSecret(0, 1, "abcdef") }, ErrLocked},
		{"a text column deleted while locked", func() (Table, error) { return stored.DeleteColumn(2) }, nil},
		{"a text cell set while locked", func() (Table, error) { return stored.SetCell(0, 2, "x") }, nil},
		{"a column renamed while locked", func() (Table, error) { return stored.RenameColumn(1, "Pass") }, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.edit()
			if !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
			if tc.want == nil {
				if err := got.Validate(); err != nil {
					t.Errorf("the result is not valid: %v", err)
				}
			}
		})
	}
}

// Changing what a column holds moves its values between the table's cells
// and its secrets; the blob and the key go when no secret column is left.
func TestKindChanges(t *testing.T) {
	s, mem := keyed(t)
	id := savedSecrets(t, s).ID
	account, blob := keyOf(t, s, id), s.blobPath(id, sealOf(t, s, id))
	tb := unlocked(t, s, id)
	tb, err := tb.SetKind(1, KindText)
	if err != nil {
		t.Fatal(err)
	}
	if tb.Cells[0][1] != "hunter2" || tb.Columns[1].Kind != KindText || tb.HasSecret() {
		t.Fatalf("the column in the clear: %q %v", grid(tb), tb.Columns)
	}
	if _, err := s.Save(tb); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(blob); err == nil || mem.Has(account) {
		t.Errorf("no secret column is left: the blob is %v and the key %v", err == nil, mem.Has(account))
	}
	if got, _ := s.Get(id); got.Locked || got.Cells[1][1] != "swordfish" {
		t.Errorf("the dataset after: %+v", got)
	}
	// And back: a column that was text is sealed under a new key.
	tb, _ = s.Get(id)
	tb, err = tb.SetKind(1, KindSecret)
	if err != nil {
		t.Fatal(err)
	}
	if tb.Cells[0][1] != Filled || tb.Cells[1][1] != Filled {
		t.Fatalf("the column sealed: %q", grid(tb))
	}
	if _, err := s.Save(tb); err != nil {
		t.Fatal(err)
	}
	if got := values(t, s, id, "Password"); !slices.Equal(got, secretValues) {
		t.Errorf("after the way back: %q", got)
	}
	data, _ := os.ReadFile(s.path(id))
	if bytes.Contains(data, []byte("hunter2")) {
		t.Errorf("the file keeps the text after the column was sealed")
	}
}

func TestRenamingASecretColumnRelabelsItsValues(t *testing.T) {
	s, _ := keyed(t)
	tb := unlocked(t, s, savedSecrets(t, s).ID)
	got, err := tb.RenameColumn(1, "Pass")
	if err != nil {
		t.Fatal(err)
	}
	v, ok := got.secrets.Value(1, "Pass")
	if !ok || v.Mask() != "🔒Pass" {
		t.Errorf("%v, %v", v.Mask(), ok)
	}
	if _, ok := got.secrets.Value(1, "Password"); ok {
		t.Error("the old name finds a value")
	}
}

// Every save of secrets is a new seal: a new key and blob, and the old ones
// go once the file names the new. A key lost while the secrets were open is
// there again after the save.
func TestSaveSealsAnew(t *testing.T) {
	s, mem := keyed(t)
	tb := savedSecrets(t, s)
	first := sealOf(t, s, tb.ID)
	for i, edit := range []string{"new-pass", "newer-pass"} {
		edited, err := unlocked(t, s, tb.ID).SetSecret(0, 1, edit)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Save(edited); err != nil {
			t.Fatal(err)
		}
		if sealOf(t, s, tb.ID) == first {
			t.Errorf("save %d: the seal is the same", i+1)
		}
		if mem.Has(keyAccount(tb.ID, first)) || fileExists(s.blobPath(tb.ID, first)) {
			t.Errorf("save %d: the old key or blob stays", i+1)
		}
		first = sealOf(t, s, tb.ID)
		if got := values(t, s, tb.ID, "Password"); !slices.Equal(got, []string{edit, "swordfish"}) {
			t.Errorf("save %d: %q", i+1, got)
		}
	}
	if blobs, _ := filepath.Glob(s.blobPath(tb.ID, "*")); len(blobs) != 1 {
		t.Errorf("blobs %v", blobs)
	}
	open := unlocked(t, s, tb.ID)
	mem.Delete(keyAccount(tb.ID, first))
	if _, err := s.Save(open); err != nil || !mem.Has(keyOf(t, s, tb.ID)) {
		t.Errorf("save with the key gone: %v", err)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// A dataset whose key is gone is Locked: its text can be edited and nothing
// that moves its secret cells.
func TestLockedWhenTheKeyIsGone(t *testing.T) {
	s, mem := keyed(t)
	tb := savedSecrets(t, s)
	mem.Delete(keyOf(t, s, tb.ID))
	got, _ := s.Get(tb.ID)
	if !got.Locked {
		t.Error("not locked")
	}
	if _, err := s.Unlock(context.Background(), tb.ID, "test"); !errors.Is(err, ErrKeyGone) {
		t.Errorf("unlock: %v", err)
	}
	edited, _ := got.SetCell(0, 2, "changed")
	if _, err := s.Save(edited); err != nil {
		t.Errorf("saving a text edit: %v", err)
	}
	// A table that moved a secret cell is refused.
	moved, _ := s.Get(tb.ID)
	moved.Cells[0][1] = ""
	if _, err := s.Save(moved); !errors.Is(err, ErrLocked) {
		t.Errorf("a moved cell: %v", err)
	}
	// An import over the dataset brings the cells back.
	fresh := imported(t)
	fresh.ID = tb.ID
	if _, err := s.Save(fresh); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(tb.ID); got.Locked {
		t.Error("still locked after the import")
	}
}

func TestDeleteRemovesTheBlobAndTheKey(t *testing.T) {
	s, mem := keyed(t)
	tb := savedSecrets(t, s)
	account, blob := keyOf(t, s, tb.ID), s.blobPath(tb.ID, sealOf(t, s, tb.ID))
	if err := s.Delete(tb.ID); err != nil {
		t.Fatal(err)
	}
	if fileExists(blob) {
		t.Error("the blob stays")
	}
	if mem.Has(account) {
		t.Error("the key stays")
	}
}

// A store with no keychain, or one the system does not support, keeps no
// secret column.
func TestNoKeychainKeepsNoSecretColumn(t *testing.T) {
	dir := t.TempDir()
	withKeys := Open(dir, &secret.Memory{})
	tb := savedSecrets(t, withKeys)
	for name, keys := range map[string]secret.Store{"none": nil, "unsupported": &unsupported{}} {
		t.Run(name, func(t *testing.T) {
			s := Open(dir, keys)
			if s.Keychain() {
				t.Error("a keychain")
			}
			if _, err := s.Save(imported(t)); !errors.Is(err, ErrNoKeychain) {
				t.Errorf("save: %v", err)
			}
			if _, err := s.Unlock(context.Background(), tb.ID, "test"); !errors.Is(err, ErrNoKeychain) {
				t.Errorf("unlock: %v", err)
			}
			if got, _ := s.Get(tb.ID); !got.Locked {
				t.Error("a dataset with secrets is not locked")
			}
			plain := sample()
			plain.Name = "Plain " + name
			if _, err := s.Save(plain); err != nil {
				t.Errorf("a text dataset: %v", err)
			}
		})
	}
}

type unsupported struct{ secret.Memory }

func (*unsupported) Supported() bool { return false }

func TestOnChange(t *testing.T) {
	s, _ := keyed(t)
	var got []string
	cancel := s.OnChange(func(id string) { got = append(got, id) })
	tb := savedSecrets(t, s)
	s.Save(tb)
	s.Delete(tb.ID)
	if want := []string{tb.ID, tb.ID, tb.ID}; !slices.Equal(got, want) {
		t.Errorf("calls %v, want %v", got, want)
	}
	cancel()
	savedSecrets(t, s)
	if len(got) != 3 {
		t.Errorf("a cancelled call: %v", got)
	}
	if _, err := s.Save(Table{}); err == nil || len(got) != 3 {
		t.Errorf("a refused save called: %v", got)
	}
}

func TestCSVLeavesOutSecretColumns(t *testing.T) {
	out := string(imported(t).CSV())
	if want := "\uFEFFEmail,Note\nli@x.test,a\nbo@x.test,b\n"; out != want {
		t.Errorf("%q, want %q", out, want)
	}
}

// Merge moves secret cells between the tables' secrets, and only when they
// are unlocked.
func TestMergeSecrets(t *testing.T) {
	s, _ := keyed(t)
	id := savedSecrets(t, s).ID
	in := parseSecret(t, "more.csv", "Email,Password,PIN\nbo@x.test,newpass1,1234\ncy@x.test,cypass12,\n")
	got, err := Merge(unlocked(t, s, id), in, "Email")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(got); err != nil {
		t.Fatal(err)
	}
	if got := values(t, s, id, "Password"); !slices.Equal(got, []string{"hunter2", "newpass1", "cypass12"}) {
		t.Errorf("Password %q", got)
	}
	if got := values(t, s, id, "PIN"); !slices.Equal(got, []string{"", "1234", ""}) {
		t.Errorf("PIN %q", got)
	}
	locked, _ := s.Get(id)
	if _, err := Merge(locked, in, "Email"); !errors.Is(err, ErrLocked) {
		t.Errorf("into a locked table: %v", err)
	}
	text := Table{Info: Info{Columns: []Column{{Name: "Email"}, {Name: "Note"}}}, Cells: rows("li@x.test|met", "dee@x.test|new")}
	if _, err := Merge(locked, text, "Email"); !errors.Is(err, ErrLocked) {
		t.Errorf("a row added to a locked table: %v", err)
	}
	text.Cells = text.Cells[:1]
	got, err = Merge(locked, text, "Email")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(got); err != nil {
		t.Errorf("a text cell changed in a locked table: %v", err)
	}
}

// A secret column goes only into a secret column, never into text.
func TestMergeKeepsSecretsOutOfText(t *testing.T) {
	into, err := ParseText("a.csv", []byte("Email,Password\nli@x.test,old\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := parseSecret(t, "b.csv", "Email,Password\nbo@x.test,newpass1\n")
	defer in.Close()
	var e *SecretIntoError
	if _, err := Merge(into, in, "Email"); !errors.As(err, &e) || e.Column != "Password" {
		t.Errorf("a secret into text: %v", err)
	}
}
