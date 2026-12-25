package webconsole

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// The page offers Hand back by inControl: a phone the person holds may read
// as locked.
func TestPhoneInControlWhileLocked(t *testing.T) {
	s := testServerWith(t, Options{Fleet: newFakeFleet()})
	d := gateway.DeviceView{Info: driver.Info{ID: "p1"}, Status: gateway.DeviceLocked, InControl: true}
	b, err := json.Marshal(s.phoneOf(d, nil, nil))
	if err != nil || !strings.Contains(string(b), `"inControl":true`) {
		t.Errorf("%s, %v", b, err)
	}
}
