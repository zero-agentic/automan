package gateway

import (
	"testing"

	"github.com/zero-agentic/automan/internal/driver"
)

// An iPhone's tile is live while a task runs on it, the person holds it, a
// handoff waits on it or the person keeps it live; an Android phone's tile
// stays live.
func TestTileLive(t *testing.T) {
	iphone := DeviceView{Info: driver.Info{ID: "iphone", Platform: driver.IOS, State: driver.StateOnline}, Status: DeviceIdle}
	android := DeviceView{Info: driver.Info{ID: "pixel", Platform: driver.Android, State: driver.StateOnline}, Status: DeviceIdle}
	working := &TaskView{ID: "t1", State: TaskWorking}
	paused := &TaskView{ID: "t2", State: TaskPaused}
	done := &TaskView{ID: "t3", State: TaskDone}
	inControl := iphone
	inControl.Status = DeviceInControl
	handoff := []NeedView{{ID: "n1", Kind: NeedHandoff, DeviceID: "iphone"}}
	elsewhere := []NeedView{{ID: "n2", Kind: NeedHandoff, DeviceID: "pixel"}}
	for _, tc := range []struct {
		name     string
		d        DeviceView
		t        *TaskView
		needs    []NeedView
		liveIdle bool
		want     bool
	}{
		{"idle iPhone", iphone, nil, nil, false, false},
		{"iPhone after its task", iphone, done, nil, false, false},
		{"iPhone with a task", iphone, working, nil, false, true},
		{"iPhone with a paused task", iphone, paused, nil, false, true},
		{"iPhone the person holds", inControl, nil, nil, false, true},
		{"iPhone handed to the person", iphone, nil, handoff, false, true},
		{"iPhone with a handoff on another phone", iphone, nil, elsewhere, false, false},
		{"iPhone kept live", iphone, nil, nil, true, true},
		{"idle Android phone", android, nil, nil, false, true},
	} {
		if got := TileLive(tc.d, tc.t, tc.needs, tc.liveIdle); got != tc.want {
			t.Errorf("%s: TileLive = %v, want %v", tc.name, got, tc.want)
		}
	}
}
