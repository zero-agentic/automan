package dataset

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"unicode/utf8"

	"github.com/zero-agentic/automan/internal/secret"
)

// Secrets are the secret cells of a dataset in memory, a secret.Value each:
// cells[row][k] for the k-th secret column. A Table holds them while it is
// edited. They come from Parse, from Store.Unlock (which asks the person) and
// from the edits, which give a copy each; Close zeroes every value any of the
// copies ever held.
type Secrets struct {
	mu    sync.Mutex
	vault *vault
	id    string // the dataset whose key they were opened or sealed with
	key   []byte
	names []string // the secret columns, in the table's order
	cells [][]secret.Value
}

// vault is what the copies of some secrets share: every value and key made
// for them, so that closing one closes all.
type vault struct {
	mu     sync.Mutex
	closed bool
	values []secret.Value
	keys   [][]byte
}

func newSecrets(names []string, rows int) *Secrets {
	x := &Secrets{vault: &vault{}, names: slices.Clone(names), cells: make([][]secret.Value, rows)}
	for r := range x.cells {
		x.cells[r] = make([]secret.Value, len(names))
	}
	return x
}

// value is a cell's value, labelled with its column; the zero Value for an
// empty cell.
func (x *Secrets) value(column, text string) secret.Value {
	if text == "" {
		return secret.Value{}
	}
	v := secret.NewValue(column, text)
	x.vault.mu.Lock()
	x.vault.values = append(x.vault.values, v)
	x.vault.mu.Unlock()
	return v
}

// usable reports whether there are cells to read and edit.
func (x *Secrets) usable() bool {
	if x == nil {
		return false
	}
	x.vault.mu.Lock()
	defer x.vault.mu.Unlock()
	return !x.vault.closed
}

// Value is the cell of the row, counted from 1, in the secret column of that
// name. It is false when the column is not a secret one, the row is not there
// or the secrets are closed; an empty cell is a Value with no length.
func (x *Secrets) Value(row int, column string) (secret.Value, bool) {
	if !x.usable() {
		return secret.Value{}, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	k := slices.Index(x.names, column)
	if k < 0 || row < 1 || row > len(x.cells) {
		return secret.Value{}, false
	}
	return x.cells[row-1][k], true
}

// Close zeroes the values and the key, in every copy. The secrets, and the
// tables that hold them, cannot be read or edited after.
func (x *Secrets) Close() {
	if x == nil {
		return
	}
	x.vault.mu.Lock()
	defer x.vault.mu.Unlock()
	x.vault.closed = true
	for _, v := range x.vault.values {
		v.Wipe()
	}
	for _, k := range x.vault.keys {
		clear(k)
	}
}

// clone is a copy that edits can change; it shares the values' bytes, so
// Close on either zeroes them.
func (x *Secrets) clone() *Secrets {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	c := &Secrets{vault: x.vault, id: x.id, key: x.key, names: slices.Clone(x.names), cells: make([][]secret.Value, len(x.cells))}
	for r, row := range x.cells {
		c.cells[r] = slices.Clone(row)
	}
	return c
}

func (x *Secrets) set(row, k int, column, text string) { x.cells[row][k] = x.value(column, text) }

func (x *Secrets) insertRow(at int) {
	if x != nil {
		x.cells = slices.Insert(x.cells, at, make([]secret.Value, len(x.names)))
	}
}

func (x *Secrets) deleteRow(at int) {
	if x != nil {
		x.cells = slices.Delete(x.cells, at, at+1)
	}
}

func (x *Secrets) insertColumn(k int, name string, values []secret.Value) {
	x.names = slices.Insert(x.names, k, name)
	for r := range x.cells {
		x.cells[r] = slices.Insert(x.cells[r], k, values[r])
	}
}

func (x *Secrets) deleteColumn(k int) {
	x.names = slices.Delete(x.names, k, k+1)
	for r := range x.cells {
		x.cells[r] = slices.Delete(x.cells[r], k, k+1)
	}
}

// rename gives the k-th column another name, and its values the label.
func (x *Secrets) rename(k int, name string) {
	x.names[k] = name
	for r, row := range x.cells {
		row[k].Open(func(plain string) error {
			x.cells[r][k] = x.value(name, plain)
			return nil
		})
	}
}

// check reports why the secrets are not those of the table: another shape, a
// cell that Cells shows wrongly, a value too short.
func (x *Secrets) check(t Table) error {
	var names []string
	for _, c := range t.Columns {
		if c.Kind == KindSecret {
			names = append(names, c.Name)
		}
	}
	if len(x.cells) != len(t.Cells) || !slices.Equal(x.names, names) {
		return ErrSecrets
	}
	for r, row := range x.cells {
		if len(row) != len(names) {
			return ErrSecrets
		}
		k := 0
		for c, col := range t.Columns {
			if col.Kind != KindSecret {
				continue
			}
			v := row[k]
			k++
			want := ""
			if v.Len() > 0 {
				want = Filled
			}
			if want != t.Cells[r][c] {
				return fmt.Errorf("%w: row %d, column %q", ErrSecrets, r+1, col.Name)
			}
			short := false
			v.Open(func(p string) error { short = p != "" && utf8.RuneCountInString(p) < MinSecret; return nil })
			if short {
				return fmt.Errorf("%w: row %d, column %q", ErrSecretShort, r+1, col.Name)
			}
		}
	}
	return nil
}

// plain is the secrets as the blob holds them before sealing: a JSON matrix of
// rows by secret columns. The caller zeroes it.
func (x *Secrets) plain() ([]byte, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	m := make([][]string, len(x.cells))
	for r, row := range x.cells {
		m[r] = make([]string, len(row))
		for k, v := range row {
			v.Open(func(p string) error { m[r][k] = p; return nil })
		}
	}
	return json.Marshal(m)
}

// bind records the dataset and key the secrets are sealed with, so that the
// next save of them reuses the key.
func (x *Secrets) bind(id string, key []byte) {
	x.mu.Lock()
	x.id, x.key = id, key
	x.mu.Unlock()
	x.vault.mu.Lock()
	x.vault.keys = append(x.vault.keys, key)
	x.vault.mu.Unlock()
}

// keyFor is the key to seal under for the dataset: the one the secrets were
// opened with, or a new one (fresh).
func (x *Secrets) keyFor(id string) (key []byte, fresh bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.id == id && len(x.key) == keySize {
		return x.key, false
	}
	return newKey(), true
}

// WithSecrets is the table with the secrets that Store.Unlock opened for it,
// so that its secret cells can be set and its rows changed.
func (t Table) WithSecrets(x *Secrets) (Table, error) {
	if !x.usable() || x.id != t.ID {
		return t, ErrSecrets
	}
	t = t.clone()
	t.secrets = x.clone()
	if err := t.secrets.check(t); err != nil {
		return t, err
	}
	return t, nil
}

const keySize = 32

func newKey() []byte {
	key := make([]byte, keySize)
	rand.Read(key)
	return key
}

func encodeKey(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

func decodeKey(s string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(key) != keySize {
		return nil, fmt.Errorf("%w: the key", ErrBlob)
	}
	return key, nil
}

// aad binds a blob to its dataset.
func aad(id string) []byte { return []byte("dataset:" + id + ":1") }

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal is the nonce and the AES-256-GCM sealing of plain under key.
func seal(id string, key, plain []byte) ([]byte, error) {
	g, err := gcm(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	return g.Seal(nonce, nonce, plain, aad(id)), nil
}

// unseal opens a blob; ErrBlob when the key, the dataset or any byte is not
// the one it was sealed with.
func unseal(id string, key, blob []byte) ([]byte, error) {
	g, err := gcm(key)
	if err != nil {
		return nil, err
	}
	if len(blob) < g.NonceSize() {
		return nil, ErrBlob
	}
	plain, err := g.Open(nil, blob[:g.NonceSize()], blob[g.NonceSize():], aad(id))
	if err != nil {
		return nil, ErrBlob
	}
	return plain, nil
}
