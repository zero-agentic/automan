package tools

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// recorder records the steps of parallel operations in order.
type recorder struct {
	mu    sync.Mutex
	steps []string
}

func (r *recorder) add(s string) {
	r.mu.Lock()
	r.steps = append(r.steps, s)
	r.mu.Unlock()
}

// queued runs fn in the file's queue, recording its start and end.
func queued(t *testing.T, r *recorder, path, name string, wait time.Duration) {
	t.Helper()
	_, err := WithFileMutationQueue(path, func() (struct{}, error) {
		r.add(name + ":start")
		time.Sleep(wait)
		r.add(name + ":end")
		return struct{}{}, nil
	})
	if err != nil {
		t.Error(err)
	}
}

func TestFileMutationQueue(t *testing.T) {
	dir := tempDir(t)
	target, alias := filepath.Join(dir, "target.txt"), filepath.Join(dir, "alias.txt")
	writeFiles(t, dir, map[string]string{"target.txt": "hello\n"})
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name         string
		first, other string
		serial       bool
	}{
		{"the same file", filepath.Join(dir, "same"), filepath.Join(dir, "same"), true},
		{"different files", filepath.Join(dir, "a"), filepath.Join(dir, "b"), false},
		{"a symlink and its target", target, alias, true},
	} {
		var r recorder
		var wg sync.WaitGroup
		wg.Go(func() { queued(t, &r, c.first, "first", 30*time.Millisecond) })
		time.Sleep(5 * time.Millisecond)
		wg.Go(func() { queued(t, &r, c.other, "other", 30*time.Millisecond) })
		wg.Wait()
		serial := slices.Equal(r.steps, []string{"first:start", "first:end", "other:start", "other:end"})
		if serial != c.serial {
			t.Errorf("%s: %v", c.name, r.steps)
		}
	}
	if len(fileMutationQueues.m) != 0 {
		t.Errorf("queues left: %v", fileMutationQueues.m)
	}
}

// slowEditOperations are the local file system, slow to read and write.
type slowEditOperations struct{ localEditOperations }

func (o slowEditOperations) ReadFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	time.Sleep(30 * time.Millisecond)
	return b, err
}

func (o slowEditOperations) WriteFile(path, content string) error {
	time.Sleep(30 * time.Millisecond)
	return os.WriteFile(path, []byte(content), 0o644)
}

func TestParallelEditsOfOneFileBothStay(t *testing.T) {
	dir := tempDir(t)
	path := filepath.Join(dir, "parallel-edit.txt")
	writeFiles(t, dir, map[string]string{"parallel-edit.txt": "alpha\nbeta\ngamma\n"})
	edit := NewEditToolDefinition(dir, EditToolOptions{Operations: slowEditOperations{}})
	var wg sync.WaitGroup
	for _, e := range [][2]string{{"alpha", "ALPHA"}, {"beta", "BETA"}} {
		wg.Go(func() {
			if _, err := execute(edit, map[string]any{"path": path, "edits": []any{map[string]any{"oldText": e[0], "newText": e[1]}}}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := readString(t, path); got != "ALPHA\nBETA\ngamma\n" {
		t.Errorf("file: %q", got)
	}
}

// funcWriteOperations write with a function.
type funcWriteOperations func(path, content string) error

func (f funcWriteOperations) WriteFile(path, content string) error { return f(path, content) }
func (funcWriteOperations) Mkdir(string) error                     { return nil }

func TestEditAndWriteShareTheQueue(t *testing.T) {
	dir := tempDir(t)
	path := filepath.Join(dir, "mixed.txt")
	writeFiles(t, dir, map[string]string{"mixed.txt": "original\n"})
	edit := NewEditToolDefinition(dir, EditToolOptions{Operations: slowEditOperations{}})
	write := NewWriteToolDefinition(dir, WriteToolOptions{Operations: funcWriteOperations(func(path, content string) error {
		time.Sleep(10 * time.Millisecond)
		return os.WriteFile(path, []byte(content), 0o644)
	})})
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := execute(edit, map[string]any{"path": path, "edits": []any{map[string]any{"oldText": "original", "newText": "edited"}}}, nil); err != nil {
			t.Error(err)
		}
	})
	time.Sleep(5 * time.Millisecond)
	wg.Go(func() {
		if _, err := execute(write, map[string]any{"path": path, "content": "replacement\n"}, nil); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	if got := readString(t, path); got != "replacement\n" {
		t.Errorf("file: %q", got)
	}
}

// TestAbortedWriteKeepsTheQueue: a write whose context ends while it writes
// fails with "Operation aborted", and the next write of the file waits for
// it to finish.
func TestAbortedWriteKeepsTheQueue(t *testing.T) {
	dir := tempDir(t)
	path := filepath.Join(dir, "abort-write.txt")
	started, finish, secondStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var firstDone bool
	write := NewWriteToolDefinition(dir, WriteToolOptions{Operations: funcWriteOperations(func(path, content string) error {
		if content == "first\n" {
			close(started)
			<-finish
			firstDone = true
		} else {
			if !firstDone {
				t.Error("the second write started before the first ended")
			}
			close(secondStarted)
		}
		return os.WriteFile(path, []byte(content), 0o644)
	})})
	ctx, cancel := context.WithCancel(context.Background())
	firstErr := make(chan error)
	go func() {
		_, err := executeCtx(ctx, write, map[string]any{"path": path, "content": "first\n"}, nil)
		firstErr <- err
	}()
	<-started
	cancel()
	secondErr := make(chan error)
	go func() {
		_, err := execute(write, map[string]any{"path": path, "content": "second\n"}, nil)
		secondErr <- err
	}()
	select {
	case <-secondStarted:
		t.Fatal("the second write did not wait")
	case <-time.After(20 * time.Millisecond):
	}
	close(finish)
	if err := <-firstErr; err == nil || err.Error() != "Operation aborted" {
		t.Errorf("first write: %v", err)
	}
	if err := <-secondErr; err != nil {
		t.Error(err)
	}
	if got := readString(t, path); got != "second\n" {
		t.Errorf("file: %q", got)
	}
}
