package webconsole

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/schedule"
)

// A flow schedule's phones changed on the page are the ones the computer
// reads, and only the page's own changes go through.
func TestEditSchedule(t *testing.T) {
	st, err := schedule.Open(t.TempDir() + "/schedules.json")
	if err != nil {
		t.Fatal(err)
	}
	sc, err := st.Save(schedule.Schedule{Flow: "check-in", Target: schedule.Target{Phones: []string{"a1"}}, Repeat: schedule.Daily, Times: []string{"09:00"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s := testServerWith(t, Options{Fleet: newFakeFleet(), Schedules: st})
	owner := "100.64.0.2"
	if w := requestBody(s, "PUT", "/api/schedules/"+sc.ID, owner, `{"target":{"phones":["a1","a2"]}}`); w.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", w.Code, w.Body)
	}
	if got, _ := st.Get(sc.ID); !slices.Equal(got.Target.Phones, []string{"a1", "a2"}) || got.Flow != "check-in" {
		t.Fatalf("saved %+v", got)
	}
	if w := requestBody(s, "POST", "/api/schedules/"+sc.ID+"/pause", owner, `{"paused":true}`); w.Code != http.StatusOK {
		t.Fatalf("pause: %d", w.Code)
	}
	if got, _ := st.Get(sc.ID); !got.Paused {
		t.Fatal("not paused")
	}
}
