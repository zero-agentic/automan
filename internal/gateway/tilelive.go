package gateway

import "github.com/zero-agentic/automan/internal/driver"

// TileLive reports whether a phone's tile among all phones shows its live
// screen rather than its last picture. t is the phone's task, nil when it
// has none, and needs the open requests. An iPhone's tile is live only while
// a task runs on it, the person holds it or a handoff waits on it: while a
// view of its display stream is open, iOS shows screen sharing and never
// locks the phone by itself. An Android phone's stream (scrcpy, which does
// not turn the screen on) costs the phone nothing, so its tile stays live,
// as does an iPhone the person keeps live while idle (liveIdle).
func TileLive(d DeviceView, t *TaskView, needs []NeedView, liveIdle bool) bool {
	if d.Info.Platform != driver.IOS || d.Status == DeviceInControl || liveIdle {
		return true
	}
	if t != nil && (t.State == TaskWorking || t.State == TaskWaiting || t.State == TaskPaused) {
		return true
	}
	for _, n := range needs {
		if n.Kind == NeedHandoff && n.DeviceID == d.Info.ID {
			return true
		}
	}
	return false
}
