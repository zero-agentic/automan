package history

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// onlyRecording is a task's one recording.
func onlyRecording(t *testing.T, s *Store, id string) Recording {
	t.Helper()
	recs, err := s.Recordings(context.Background(), id)
	if err != nil || len(recs) != 1 {
		t.Fatalf("recordings of %s: %+v, %v", id, recs, err)
	}
	return recs[0]
}

// A task continued has a recording for each stretch, each a file of its own,
// in the order they ran; making the later one smaller leaves the earlier one.
func TestRecordingsOfStretches(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	saveEnded(t, s, "t1", at)
	later := saveRecFile(t, s, "t1", at.Add(time.Minute))
	first := saveRecFile(t, s, "t1", at)
	if first == later {
		t.Fatalf("both stretches record to %s", first)
	}
	recs, err := s.Recordings(ctx, "t1")
	if err != nil || len(recs) != 2 || recs[0].Path != first || recs[1].Path != later || !recs[0].Started.Equal(at) {
		t.Fatalf("recordings %+v, %v", recs, err)
	}
	if err := os.WriteFile(RecordingTemp(later), []byte("smaller"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReplaceRecording(ctx, Recording{TaskID: "t1", Path: later, Codec: "h264", Size: 7}); err != nil || !ok {
		t.Fatalf("ReplaceRecording: %v, %v", ok, err)
	}
	if got, err := os.ReadFile(first); err != nil || string(got) != "not a real recording" {
		t.Errorf("the first stretch's file holds %q, %v", got, err)
	}
	if recs, _ := s.Recordings(ctx, "t1"); len(recs) != 2 || recs[0].Size != 20 || recs[1].Size != 7 {
		t.Errorf("recordings after the replace %+v", recs)
	}
}

func TestReplaceRecording(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)

	small := []byte("smaller")
	if err := os.WriteFile(RecordingTemp(path), small, 0o600); err != nil {
		t.Fatal(err)
	}
	ok, err := s.ReplaceRecording(ctx, Recording{TaskID: "t1", Path: path, Length: 2 * time.Second, Codec: "h264",
		Width: 4, Height: 6, Size: int64(len(small))})
	if err != nil || !ok {
		t.Fatalf("ReplaceRecording: %v, %v", ok, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(small) {
		t.Fatalf("the file holds %q, %v", got, err)
	}
	r := onlyRecording(t, s, "t1")
	if r.Length != 2*time.Second || r.Codec != "h264" || r.Width != 4 || r.Height != 6 || r.Size != int64(len(small)) ||
		!r.Started.Equal(at) {
		t.Errorf("row %+v", r)
	}
	if _, err := os.Stat(RecordingTemp(path)); !os.IsNotExist(err) {
		t.Errorf("the new file is still there: %v", err)
	}
}

func TestReplaceRecordingOfADeletedTask(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	if err := os.WriteFile(RecordingTemp(path), []byte("smaller"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteTasks(ctx, []string{"t1"}, nil); err != nil {
		t.Fatal(err)
	}
	ok, err := s.ReplaceRecording(ctx, Recording{TaskID: "t1", Path: path, Codec: "h264"})
	if err != nil || ok {
		t.Fatalf("ReplaceRecording of a deleted task: %v, %v", ok, err)
	}
	for _, p := range []string{path, RecordingTemp(path)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is back: %v", filepath.Base(p), err)
		}
	}
}

func TestRemoveRecordingTemps(t *testing.T) {
	s := openStore(t)
	at := time.Now()
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	if err := os.WriteFile(RecordingTemp(path), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveRecordingTemps(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(RecordingTemp(path)); !os.IsNotExist(err) {
		t.Errorf("the unfinished file is still there: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the recording is gone: %v", err)
	}
}

func TestRecordingsDir(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	at := time.Now()
	saveEnded(t, s, "before", at)
	before := saveRecFile(t, s, "before", at)

	dir := t.TempDir()
	if err := s.SetRecordingsDir(dir); err != nil {
		t.Fatal(err)
	}
	saveEnded(t, s, "after", at)
	after := saveRecFile(t, s, "after", at)
	if want := filepath.Join(dir, at.Format("2006-01"), fmt.Sprintf("after-%d.mp4", at.UnixMilli())); after != want {
		t.Fatalf("a new recording goes to %s, want %s", after, want)
	}
	// The one made before stays where it is, and both are found after the
	// folder changes back.
	if err := s.SetRecordingsDir(""); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"before": before, "after": after} {
		if r := onlyRecording(t, s, id); r.Path != want {
			t.Errorf("the recording of %s is %s, want %s", id, r.Path, want)
		}
	}
	if _, err := s.DeleteTasks(ctx, []string{"after"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(after); !os.IsNotExist(err) {
		t.Errorf("deleting the task left its recording: %v", err)
	}
	if err := s.SetRecordingsDir("relative"); err == nil {
		t.Error("a relative folder was taken")
	}
}

func TestRecordingsDirNotThere(t *testing.T) {
	s := openStore(t)
	if err := s.SetRecordingsDir(filepath.Join(t.TempDir(), "unplugged")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	path, err := s.RecordingPath("t1", now)
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(s.Dir(), path); err != nil || rel != filepath.Join("recordings", now.Format("2006-01"), fmt.Sprintf("t1-%d.mp4", now.UnixMilli())) {
		t.Errorf("with the folder not there, a recording goes to %s", path)
	}
}

func TestWipeKeepsTheRecordingsFolder(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	dir := t.TempDir()
	other := filepath.Join(dir, "mine.txt")
	if err := os.WriteFile(other, []byte("the person's own file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRecordingsDir(dir); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	if err := os.WriteFile(RecordingTemp(path), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveRecordingTemps(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(RecordingTemp(path)); !os.IsNotExist(err) {
		t.Errorf("the unfinished file is still there: %v", err)
	}
	if err := s.Wipe(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Wipe left the recording: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("Wipe removed the folder's other files: %v", err)
	}
}

func TestRecordingsDirUnplugged(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	disk := filepath.Join(t.TempDir(), "disk")
	if err := os.Mkdir(disk, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRecordingsDir(disk); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)

	// The disk goes away; the task is deleted meanwhile.
	away := disk + "-away"
	if err := os.Rename(disk, away); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteTasks(ctx, []string{"t1"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prune(ctx, time.Now().Add(-time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	// Back again: the next prune removes the recording.
	if err := os.Rename(away, disk); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the recording should still be on the disk until a prune: %v", err)
	}
	if _, err := s.Prune(ctx, time.Now().Add(-time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the recording of the deleted task is still there: %v", err)
	}
	if left, err := s.strings(ctx, `SELECT path FROM recording_removals`); err != nil || len(left) != 0 {
		t.Errorf("recording_removals holds %v, %v", left, err)
	}
}

func TestRecordingsDirInHistoryFolder(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	mine := filepath.Join(s.Dir(), "mine")
	if err := os.Mkdir(mine, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(mine, "notes.txt")
	if err := os.WriteFile(other, []byte("the person's own file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRecordingsDir(mine); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	if err := s.Wipe(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Wipe left the recording: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("Wipe removed the folder's other files: %v", err)
	}
}

func TestReplaceRecordingInRecordingsDir(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.SetRecordingsDir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	// The folder changes back before the recording is made smaller.
	if err := s.SetRecordingsDir(""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(RecordingTemp(path), []byte("smaller"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok, err := s.ReplaceRecording(ctx, Recording{TaskID: "t1", Path: path, Codec: "h264", Size: 7})
	if err != nil || !ok {
		t.Fatalf("ReplaceRecording: %v, %v", ok, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "smaller" {
		t.Errorf("the file holds %q, %v", got, err)
	}
}

func TestRecordingsDirNotInAutomansRecordings(t *testing.T) {
	s := openStore(t)
	if err := s.SetRecordingsDir(filepath.Join(s.Dir(), "recordings", "mine")); err == nil {
		t.Error("a folder in Automan's own recordings folder was taken")
	}
}

// pending returns the recordings waiting in recording_removals.
func pending(t *testing.T, s *Store) []string {
	t.Helper()
	left, err := s.strings(context.Background(), `SELECT path FROM recording_removals`)
	if err != nil {
		t.Fatal(err)
	}
	return left
}

// TestRecordingsDirReadOnly checks that a recording in a chosen folder that
// is there but cannot be removed (a disk mounted read-only) is not
// forgotten: it waits until it can be removed.
func TestRecordingsDirReadOnly(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.SetRecordingsDir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	readOnly(t, filepath.Dir(path))

	if _, err := s.DeleteTasks(ctx, []string{"t1"}, nil); err == nil {
		t.Error("DeleteTasks reported no error for the recording it could not remove")
	}
	if left := pending(t, s); len(left) != 1 || left[0] != path {
		t.Fatalf("recording_removals holds %v, want the recording", left)
	}
	// Still read-only at the next pass: it keeps waiting.
	if err := s.RemovePendingRecordings(ctx); err == nil {
		t.Error("RemovePendingRecordings reported no error for the recording it could not remove")
	}
	if left := pending(t, s); len(left) != 1 {
		t.Fatalf("recording_removals holds %v after a failed removal", left)
	}
	writable(t, filepath.Dir(path))
	if err := s.RemovePendingRecordings(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the recording of the deleted task is still there: %v", err)
	}
	if left := pending(t, s); len(left) != 0 {
		t.Errorf("recording_removals holds %v", left)
	}
}

// TestRecordingsDirBackReadOnly checks that a recording that waited for its
// folder keeps waiting when the folder comes back read-only.
func TestRecordingsDirBackReadOnly(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	disk := filepath.Join(t.TempDir(), "disk")
	if err := os.Mkdir(disk, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRecordingsDir(disk); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	saveEnded(t, s, "t1", at)
	path := saveRecFile(t, s, "t1", at)
	away := disk + "-away"
	if err := os.Rename(disk, away); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteTasks(ctx, []string{"t1"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, disk); err != nil {
		t.Fatal(err)
	}
	readOnly(t, filepath.Dir(path))
	if err := s.RemovePendingRecordings(ctx); err == nil {
		t.Error("RemovePendingRecordings reported no error for the recording it could not remove")
	}
	if left := pending(t, s); len(left) != 1 || left[0] != path {
		t.Fatalf("recording_removals holds %v, want the recording still waiting", left)
	}
	writable(t, filepath.Dir(path))
	if err := s.RemovePendingRecordings(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the recording of the deleted task is still there: %v", err)
	}
	if left := pending(t, s); len(left) != 0 {
		t.Errorf("recording_removals holds %v", left)
	}
}

func TestCheckRecordingsDirFollowsLinks(t *testing.T) {
	s := openStore(t)
	own := filepath.Join(s.Dir(), "recordings")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(own)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(own, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	for _, dir := range []string{
		own,
		filepath.Join(own, "sub"),
		link,                               // a link to it
		filepath.Join(link, "not", "yet"),  // a folder not made yet, through the link
		filepath.Join(resolved, "2026-11"), // by its resolved path (/private/var for /var on macOS)
	} {
		if err := s.CheckRecordingsDir(dir); !errors.Is(err, ErrRecordingsDirInside) {
			t.Errorf("CheckRecordingsDir(%s) = %v, want ErrRecordingsDirInside", dir, err)
		}
		if err := s.SetRecordingsDir(dir); err == nil {
			t.Errorf("SetRecordingsDir(%s) took it", dir)
		}
	}
	for _, dir := range []string{"", s.Dir(), own + "-mine", filepath.Join(t.TempDir(), "elsewhere")} {
		if err := s.CheckRecordingsDir(dir); err != nil {
			t.Errorf("CheckRecordingsDir(%s) = %v", dir, err)
		}
	}
}
