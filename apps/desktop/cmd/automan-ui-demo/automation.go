//go:build e2e

package main

// The e2e build drives the demo through MyGo's automation socket:
//
//	go build -tags e2e -o /tmp/automan-ui-demo ./apps/desktop/cmd/automan-ui-demo
//	MYGO_AUTOMATION=/tmp/automan.sock /tmp/automan-ui-demo
import _ "github.com/egoist/mygo/plugins/automation"
