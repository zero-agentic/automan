package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// EnsureToken returns the agent token, creating it (mode 0600) when missing.
// The gateway and agents' `automan mcp` may call it at the same time on a
// first run, so the file appears with its whole token at once, and every
// caller gets the same one.
func EnsureToken(path string) (string, error) {
	tok, err := readToken(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return tok, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if tok, err = newToken(); err != nil {
		return "", err
	}
	switch err := placeToken(path, tok); {
	case err == nil:
		return tok, nil
	case errors.Is(err, fs.ErrExist):
		// Another process won the race; use its token.
		return readToken(path)
	default:
		return "", err
	}
}

// NewToken replaces the agent token with a new one (mode 0600) and returns
// it, as when the person makes a new token in Settings. The new file takes
// the old one's place in one step, so a reader gets the old token or the
// new one, never a part of either.
func NewToken(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tok, err := newToken()
	if err != nil {
		return "", err
	}
	tmp, err := writeTokenTemp(path, tok)
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tok, nil
}

// newToken makes a random agent token.
func newToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// writeTokenTemp writes tok to a new temporary file beside path, readable
// only by the user, and returns its name for moving it into place.
func writeTokenTemp(path, tok string) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agent-token-*")
	if err != nil {
		return "", err
	}
	_, err = tmp.WriteString(tok + "\n")
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// readToken reads the agent token. A file still empty is being written by
// another process (where placeToken cannot link), so it waits a moment
// for the token.
func readToken(path string) (string, error) {
	for wait := 0; ; wait++ {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if tok := strings.TrimSpace(string(b)); tok != "" {
			if runtime.GOOS != "windows" {
				if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
					if err := os.Chmod(path, 0o600); err != nil {
						return "", fmt.Errorf("agent token %s is readable by others and cannot be fixed: %w", path, err)
					}
				}
			}
			return tok, nil
		}
		if wait == 50 {
			return "", fmt.Errorf("agent token %s is empty; delete it and restart Automan", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// placeToken creates the token file holding tok, or fails with
// fs.ErrExist. It writes a temporary file and links it into place, so
// nobody reads a half-written token. Where links do not work, it creates
// the file and then writes it, and readers wait for the token.
func placeToken(path, tok string) error {
	tmp, err := writeTokenTemp(path, tok)
	if err != nil {
		return err
	}
	err = os.Link(tmp, path)
	os.Remove(tmp)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	var le *os.LinkError
	if !errors.As(err, &le) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(tok + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
