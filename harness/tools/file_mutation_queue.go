package tools

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sync"
	"syscall"
)

// fileMutationQueues hold one lock per file being changed, by the file's
// real path.
var fileMutationQueues = struct {
	sync.Mutex
	m map[string]*fileQueue
}{m: map[string]*fileQueue{}}

type fileQueue struct {
	// turn is held by the change that runs; its length is 1.
	turn  chan struct{}
	users int
}

// mutationQueueKey is path's real path, or path when it does not exist yet.
func mutationQueueKey(path string) (string, error) {
	resolved, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(resolved)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return resolved, nil
	}
	return real, err
}

// WithFileMutationQueue runs fn alone among the changes of the same file,
// a symlink and its target being one file; changes of other files run in
// parallel.
func WithFileMutationQueue[T any](path string, fn func() (T, error)) (T, error) {
	var zero T
	key, err := mutationQueueKey(path)
	if err != nil {
		return zero, err
	}
	q := &fileMutationQueues
	q.Lock()
	fq := q.m[key]
	if fq == nil {
		fq = &fileQueue{turn: make(chan struct{}, 1)}
		q.m[key] = fq
	}
	fq.users++
	q.Unlock()
	fq.turn <- struct{}{}
	defer func() {
		<-fq.turn
		q.Lock()
		if fq.users--; fq.users == 0 {
			delete(q.m, key)
		}
		q.Unlock()
	}()
	return fn()
}
