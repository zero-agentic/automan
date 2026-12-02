package secret

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const plain = "tok_live_9f2c1d77ab"

// A Value gives its mask wherever Go turns a value into text or bytes, and
// the text only to Open.
func TestValueNeverFormats(t *testing.T) {
	v := NewValue("API Token", plain)
	type holder struct {
		Token Value
		Ptr   *Value
	}
	type hidden struct {
		token Value
		ptr   *Value
	}
	var logs bytes.Buffer
	slog.New(slog.NewTextHandler(&logs, nil)).Info("typed", "value", v)
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("typed", slog.Any("value", v), slog.Any("held", holder{v, &v}))
	jsonOf := func(x any) string { b, err := json.Marshal(x); return string(b) + fmt.Sprint(err) }
	text, _ := v.MarshalText()
	texts := map[string]string{
		"%v": fmt.Sprintf("%v", v), "%+v": fmt.Sprintf("%+v", v), "%#v": fmt.Sprintf("%#v", v), "%s": fmt.Sprintf("%s", v),
		"%q": fmt.Sprintf("%q", v), "%x": fmt.Sprintf("%x", v), "%d": fmt.Sprintf("%d", v), "pointer": fmt.Sprintf("%v", &v),
		"struct": fmt.Sprintf("%+v", holder{v, &v}), "list": fmt.Sprint([]Value{v}), "map": fmt.Sprint(map[string]Value{"a": v}),
		"error": errors.New(fmt.Sprint(v)).Error(), "wrapped": fmt.Errorf("typing %w: %v", errors.New("x"), v).Error(),
		"json": jsonOf(v), "json struct": jsonOf(holder{v, &v}), "json map": jsonOf(map[string]Value{"a": v}), "logs": logs.String(),
		"String": v.String(), "GoString": v.GoString(), "MarshalText": string(text),
	}
	for name, got := range texts {
		if strings.Contains(got, plain) || strings.Contains(got, "tok_") {
			t.Errorf("%s shows the text: %s", name, got)
		}
		if !strings.Contains(got, "🔒API Token") {
			t.Errorf("%s has no mask: %s", name, got)
		}
	}
	// fmt prints an unexported field without calling its methods: it must
	// show no text, whatever else it shows.
	h := hidden{v, &v}
	for name, got := range map[string]string{
		"%v": fmt.Sprintf("%v", h), "%+v": fmt.Sprintf("%+v", h), "%#v": fmt.Sprintf("%#v", h), "%d": fmt.Sprintf("%d", h), "list": fmt.Sprint([]hidden{h}), "map": fmt.Sprint(map[string]hidden{"a": h}),
	} {
		if strings.Contains(got, plain) || strings.Contains(got, "tok_") || strings.Contains(got, hex.EncodeToString([]byte(plain))) || strings.Contains(got, "116 111 107") {
			t.Errorf("unexported field, %s, shows the text: %s", name, got)
		}
	}
}

func TestValueOpen(t *testing.T) {
	v := NewValue("API Token", plain)
	copied := v
	var got string
	boom := errors.New("boom")
	if err := v.Open(func(p string) error { got = p; return boom }); err != boom || got != plain {
		t.Fatalf("Open: %q, %v", got, err)
	}
	if v.Label() != "API Token" || v.Len() != len(plain) {
		t.Errorf("label %q, len %d", v.Label(), v.Len())
	}
	v.Wipe()
	copied.Open(func(p string) error { got = p; return nil })
	if strings.Trim(got, "\x00") != "" {
		t.Errorf("a copy still holds the text after Wipe: %q", got)
	}
	var zero Value
	zero.Wipe()
	if zero.Len() != 0 || zero.String() != "🔒" {
		t.Errorf("zero value: %d, %q", zero.Len(), zero)
	}
}

// NewValue keeps its own copy.
func TestValueIsACopyOfItsText(t *testing.T) {
	b := []byte(plain)
	v := NewValue("t", string(b))
	b[0] = 'x'
	v.Open(func(p string) error {
		if p != plain {
			t.Errorf("Open gave %q", p)
		}
		return nil
	})
}

// A dataset's key is read only through Reveal, which asks.
func TestDatasetKeyIsRevealOnly(t *testing.T) {
	asked := false
	m := &Memory{Confirm: func(string) error { asked = true; return nil }}
	acct := DatasetKeyAccount("d1")
	if acct != "dataset-key:d1" {
		t.Fatalf("account %q", acct)
	}
	if err := m.Save(acct, "k"); err != nil {
		t.Fatal(err)
	}
	if got, err := Get(context.Background(), m, acct); !errors.Is(err, ErrNotModelKey) || got != "" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if got, err := m.Reveal(context.Background(), acct, "start a job"); err != nil || got != "k" || !asked {
		t.Fatalf("Reveal = %q, %v, asked %v", got, err, asked)
	}
}
