// Package api is the gateway's local API: a Unix socket (a named pipe on
// Windows) that only the current user can reach. Each connection starts with a one-line hello that
// picks its role:
//
//   - "mcp": the rest of the connection is an MCP session (newline-delimited
//     JSON-RPC), served by the gateway's MCP server. `automan mcp` is a thin
//     stdio shim that forwards to it. It must present the agent token.
//   - "control": JSON-RPC 2.0 for clients such as `automan devices`. It can read
//     devices, tasks, needs and history, and stop. Approving, handing back
//     and unlocking need the in-process UI or a client that proves user
//     presence, so the socket refuses them (except for a gateway that runs
//     only fake devices, for tests).
//
// A lock file beside the socket keeps a second gateway for the same home
// from starting.
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// address is where the gateway at socket listens: the Unix socket itself,
// or on Windows a named pipe named after its folder. Packaged (MSIX) apps
// on Windows see a virtualized AppData, so a pipe, which is not
// virtualized, works for the agents they start wherever the home is.
func address(socket string) string {
	if runtime.GOOS == "windows" {
		return pipeName(filepath.Dir(socket))
	}
	return socket
}

// pipeName is the named pipe for a runtime folder: one per folder, as with
// the socket, so that gateways of different homes stay apart. Windows
// paths ignore case.
func pipeName(run string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(run))))
	return `\\.\pipe\automan-` + hex.EncodeToString(sum[:8])
}

// socketPathLimit is the longest Unix socket path the system takes, in
// bytes: sun_path holds 108 bytes on Linux and 104 on macOS and the BSDs,
// and Go keeps room for the final NUL on both.
func socketPathLimit(goos string) int {
	if goos == "linux" {
		return 107
	}
	return 103
}

// PathTooLongError means the socket path does not fit in a Unix socket
// address, which the system reports only as "invalid argument".
type PathTooLongError struct {
	Path  string
	Limit int
}

func (e *PathTooLongError) Error() string {
	return fmt.Sprintf("the socket path %s is %d bytes, longer than the %d this system allows", e.Path, len(e.Path), e.Limit)
}

// checkSocketPath returns a PathTooLongError for a path too long to be a
// Unix socket.
func checkSocketPath(path string) error {
	if limit := socketPathLimit(runtime.GOOS); len(path) > limit {
		return &PathTooLongError{Path: path, Limit: limit}
	}
	return nil
}
