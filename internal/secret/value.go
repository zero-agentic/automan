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
// Wipe zeroes. The bytes are behind a pointer: fmt prints a Value held in an
// unexported field with its own fields, and a pointer there prints as an
// address.
type Value struct {
	held  *held
	label string
}

type held struct{ b []byte }

// NewValue is the secret text, named by label ("API Token"). It copies s.
func NewValue(label, s string) Value { return Value{held: &held{b: []byte(s)}, label: label} }

// Open calls use with the text and returns what it returns. use must not
// keep the text: Wipe cannot reach a copy of it.
func (v Value) Open(use func(plain string) error) error {
	if v.held == nil {
		return use("")
	}
	return use(string(v.held.b))
}

// Label is the name the mask shows.
func (v Value) Label() string { return v.label }

// Len is the text's length in bytes.
func (v Value) Len() int {
	if v.held == nil {
		return 0
	}
	return len(v.held.b)
}

// Wipe zeroes the text, in every copy of v.
func (v Value) Wipe() {
	if v.held != nil {
		clear(v.held.b)
	}
}

// Mask is what stands for the value wherever one is shown: 🔒 and its label.
func (v Value) Mask() string { return Mask(v.label) }

// Mask is the mask of a value labelled label, for text that names a secret
// it does not hold.
func Mask(label string) string { return "🔒" + label }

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
