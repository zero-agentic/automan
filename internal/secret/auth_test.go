package secret

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestAuthPiFormat: auth.json as pi writes it, read and changed in place.
func TestAuthPiFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	command := "!printf ' sk-command\\n'"
	if runtime.GOOS == "windows" {
		command = "!echo sk-command"
	}
	t.Setenv("AUTOMAN_TEST_KEY", "sk-env")
	file := map[string]any{
		"anthropic":  map[string]any{"type": "api_key", "key": "sk-literal"},
		"openai":     map[string]any{"type": "api_key", "key": "$AUTOMAN_TEST_KEY"},
		"deepseek":   map[string]any{"type": "api_key", "key": "${ACCOUNT}-$AUTOMAN_TEST_KEY-$$", "env": map[string]string{"ACCOUNT": "acct"}},
		"openrouter": map[string]any{"type": "api_key", "key": command},
		"zai":        map[string]any{"type": "api_key", "key": "$AUTOMAN_TEST_UNSET"},
		"google":     map[string]any{"type": "oauth", "access": "a", "refresh": "r", "expires": 1.7e12, "email": "kept"},
	}
	b, _ := json.MarshalIndent(file, "", "  ")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	a := OpenAuth(path)
	ctx := context.Background()
	for provider, want := range map[string]string{
		"anthropic": "sk-literal", "openai": "sk-env", "deepseek": "acct-sk-env-$", "openrouter": "sk-command",
	} {
		if got, err := a.Get(ctx, provider); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", provider, got, err, want)
		}
	}
	if _, err := a.Get(ctx, "zai"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("unset variable: %v", err)
	}
	if _, err := a.Get(ctx, "google"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("oauth: %v", err)
	}
	if _, err := a.Get(ctx, "qwen"); !errors.Is(err, ErrNotFound) || a.Has("qwen") || !a.Has("google") {
		t.Errorf("missing: %v", err)
	}

	if err := a.Save("deepseek", "sk-new"); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete("anthropic"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["anthropic"]; ok {
		t.Error("deleted credential kept")
	}
	if d := got["deepseek"]; d["type"] != "api_key" || d["key"] != "sk-new" || d["env"].(map[string]any)["ACCOUNT"] != "acct" {
		t.Errorf("saved credential: %v", d)
	}
	if g := got["google"]; g["email"] != "kept" || g["refresh"] != "r" {
		t.Errorf("oauth credential changed: %v", g)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestAuthRefusesABadCredential(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	os.WriteFile(path, []byte(`{"anthropic":{"type":"api_key","key":"sk"},"openai":{"type":"api_key","env":{"A":1}}}`), 0o600)
	a := OpenAuth(path)
	if _, err := a.Get(context.Background(), "anthropic"); err == nil {
		t.Fatal("read a file with a bad credential")
	}
}

func TestParseTemplate(t *testing.T) {
	t.Setenv("AUTOMAN_TEST_A", "a")
	for config, want := range map[string]string{
		"plain":              "plain",
		"$AUTOMAN_TEST_A-x":  "a-x",
		"${AUTOMAN_TEST_A}x": "ax",
		"$$AUTOMAN_TEST_A":   "$AUTOMAN_TEST_A",
		"$!x":                "!x",
		"${not a name}":      "${not a name}",
		"cost $5 or ${":      "cost $5 or ${",
	} {
		if got, ok := ResolveConfigValue(context.Background(), config, nil); !ok || got != want {
			t.Errorf("%q: %q %v; want %q", config, got, ok, want)
		}
	}
}
