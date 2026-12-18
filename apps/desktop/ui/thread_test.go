package ui

import (
	"time"

	"github.com/zero-agentic/automan/internal/convview"
)

// openRuns opens the runs of the thread a phone shows, as a click on each
// would.
func openRuns(a *app, device string) {
	th := a.threadOf(device)
	for _, it := range convview.Build(convview.Input{Conv: th.conv, Task: th.task, Now: time.Now()}) {
		if it.Kind == convview.KindRun {
			a.right.phone(device).open.Add(th.ref.key() + "/" + it.ID)
		}
	}
}
