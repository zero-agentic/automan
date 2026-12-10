package secret

import (
	"context"
	"testing"
)

// cmd.exe gets the command as written, double quotes included.
func TestCommandKeyKeepsQuotes(t *testing.T) {
	if v, ok := ResolveConfigValue(context.Background(), `!echo "sk key"`, nil); !ok || v != `"sk key"` {
		t.Fatalf("%q %v", v, ok)
	}
}
