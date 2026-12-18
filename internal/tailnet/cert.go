package tailnet

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrNoCertDomain is returned by Cert for a name the tailnet gives no
// HTTPS certificate for: its admin has not turned HTTPS certificates on.
var ErrNoCertDomain = errors.New("the tailnet gives no HTTPS certificate for this name")

// Cert has Tailscale get the HTTPS certificate of name, one of the
// status's CertDomains, and returns it and its key, PEM-encoded. They
// come through the command's output, never a file: the Mac app's command
// line can only write inside its own sandbox. Tailscale keeps the
// certificate and gets a new one only when it nears its end, so calling it
// again is cheap.
func Cert(ctx context.Context, st Status, name string) ([]byte, error) {
	return Default.Cert(ctx, st, name)
}

func (r *Reader) Cert(ctx context.Context, st Status, name string) ([]byte, error) {
	if !slices.ContainsFunc(st.CertDomains, func(d string) bool { return strings.EqualFold(d, name) }) {
		return nil, ErrNoCertDomain
	}
	find := r.Find
	if find == nil {
		find = findCommand
	}
	path, err := find()
	if err != nil {
		return nil, err
	}
	run := r.Run
	if run == nil {
		run = runCommand
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := run(ctx, path, "cert", "--cert-file", "-", "--key-file", "-", name)
	if err != nil {
		return nil, fmt.Errorf("tailscale cert: %s", commandError(err, out))
	}
	return out, nil
}
