package secret

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// Value is a secret text that cannot be formatted, logged or encoded by
// accident: every verb of fmt, String, GoString, LogValue, MarshalJSON and
// MarshalText give the mask, the lock and the label. Only Open hands the
// text out, to one function. Copies of a Value share their bytes, which
// Wipe zeroes.
type Value struct {
	b     []byte
	label string
}

// NewValue is the secret text, named by label ("API Token"). It copies text.
func NewValue(label, text string) Value { return Value{b: []byte(text), label: label} }

// Open calls use with the text and returns what it returns. use must not
// keep the text: Wipe cannot reach a copy of it.
func (v Value) Open(use func(plain string) error) error { return use(string(v.b)) }

// Label is the name the mask shows.
func (v Value) Label() string { return v.label }

// Len is the text's length in bytes.
func (v Value) Len() int { return len(v.b) }

// Wipe zeroes the text, in every copy of v.
func (v Value) Wipe() { clear(v.b) }

// Mask is what stands for the value wherever one is shown: 🔒 and its label.
func (v Value) Mask() string { return "🔒" + v.label }

func (v Value) String() string   { return v.Mask() }
func (v Value) GoString() string { return v.Mask() }

// Format gives the mask for every verb, which String alone leaves to %d
// and %x to print the bytes.
func (v Value) Format(f fmt.State, _ rune) { fmt.Fprint(f, v.Mask()) }

func (v Value) LogValue() slog.Value { return slog.StringValue(v.Mask()) }

func (v Value) MarshalText() ([]byte, error) { return []byte(v.Mask()), nil }

func (v Value) MarshalJSON() ([]byte, error) { return json.Marshal(v.Mask()) }

// DatasetKeyAccount is the account the key of a dataset's secret cells is
// saved under. Only Reveal reads it: Get refuses it, so no code reads a
// dataset's key without the person.
func DatasetKeyAccount(id string) string { return "dataset-key:" + id }
