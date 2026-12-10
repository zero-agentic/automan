package secret

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
)

// Auth is auth.json, the model services' credentials in pi's format: an
// object of credentials keyed by provider id, each {"type": "api_key",
// "key": …, "env": {…}} or {"type": "oauth", …}. A key may be "!command",
// whose output is the key, or hold $VAR and ${VAR}, from env or the
// environment (ResolveConfigValue). Automan signs in with no OAuth
// service: an oauth credential is kept as it is, and gives no key.
type Auth struct{ f file }

// OpenAuth is the credentials in the file at path, auth.json.
func OpenAuth(path string) *Auth { return &Auth{f: file{path: path}} }

// credential is one entry of auth.json.
type credential struct {
	Type string            `json:"type"`
	Key  *string           `json:"key,omitempty"`
	Env  map[string]string `json:"env,omitempty"`
}

// load reads auth.json and checks each entry, as pi does.
func (a *Auth) load() (map[string]json.RawMessage, error) {
	m, err := a.f.read()
	if err != nil {
		return nil, err
	}
	for provider, raw := range m {
		if !validCredential(raw) {
			return nil, fmt.Errorf("invalid auth.json credential for provider %q", provider)
		}
	}
	return m, nil
}

func validCredential(raw json.RawMessage) bool {
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return false
	}
	var typ string
	json.Unmarshal(v["type"], &typ)
	switch typ {
	case "api_key":
		if k, ok := v["key"]; ok {
			var s string
			if string(k) == "null" || json.Unmarshal(k, &s) != nil {
				return false
			}
		}
		if e, ok := v["env"]; ok {
			var env map[string]string
			if json.Unmarshal(e, &env) != nil || env == nil {
				return false
			}
		}
		return true
	case "oauth":
		var o struct {
			Access  *string  `json:"access"`
			Refresh *string  `json:"refresh"`
			Expires *float64 `json:"expires"`
		}
		return json.Unmarshal(raw, &o) == nil && o.Access != nil && o.Refresh != nil && o.Expires != nil
	}
	return false
}

// Has reports whether a credential is stored for the provider, without
// resolving its key.
func (a *Auth) Has(provider string) bool {
	m, err := a.load()
	_, ok := m[provider]
	return err == nil && ok
}

// Get returns the provider's API key, resolved.
func (a *Auth) Get(ctx context.Context, provider string) (string, error) {
	m, err := a.load()
	if err != nil {
		return "", err
	}
	raw, ok := m[provider]
	if !ok {
		return "", ErrNotFound
	}
	var c credential
	json.Unmarshal(raw, &c)
	if c.Type != "api_key" {
		return "", fmt.Errorf("auth.json holds an OAuth sign-in for %s, which Automan does not use: save an API key", provider)
	}
	if c.Key == nil {
		return "", ErrNotFound
	}
	key, ok := ResolveConfigValue(ctx, *c.Key, c.Env)
	if !ok {
		return "", fmt.Errorf("auth.json: the key of %s did not resolve: %s", provider, unresolved(*c.Key, c.Env))
	}
	return key, nil
}

// Save stores key as the provider's API key, keeping the entry's env.
func (a *Auth) Save(provider, key string) error {
	err := a.f.change(func(m map[string]json.RawMessage) (bool, error) {
		c := credential{Type: "api_key"}
		if raw, ok := m[provider]; ok {
			var old credential
			if json.Unmarshal(raw, &old) == nil && old.Type == "api_key" {
				c.Env = maps.Clone(old.Env)
			}
		}
		c.Key = &key
		b, err := json.Marshal(c)
		m[provider] = b
		return true, err
	})
	if err == nil {
		forgetCommand(key)
	}
	return err
}

// Delete removes the provider's credential.
func (a *Auth) Delete(provider string) error {
	return a.f.change(func(m map[string]json.RawMessage) (bool, error) {
		_, ok := m[provider]
		delete(m, provider)
		return ok, nil
	})
}
