package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/schema"
)

var writeSchema = schema.Obj(schema.Properties{
	"path":    schema.Str(schema.Schema{"description": "Path to the file to write (relative or absolute)"}),
	"content": schema.Str(schema.Schema{"description": "Content to write to the file"}),
}, schema.Schema{"open": true})

// MaxWriteBytes is the most write writes at once.
const MaxWriteBytes = 20 * 1024 * 1024

// WriteOperations are how write reaches files.
type WriteOperations interface {
	WriteFile(path, content string) error
	// Mkdir makes dir and its parents.
	Mkdir(dir string) error
}

type localWriteOperations struct{}

func (localWriteOperations) WriteFile(path, content string) error {
	return writeFileAtomic(path, content)
}
func (localWriteOperations) Mkdir(dir string) error { return os.MkdirAll(dir, 0o777) }

// WriteToolOptions are write's options.
type WriteToolOptions struct {
	// Operations default to the local file system.
	Operations WriteOperations
}

// NewWriteToolDefinition is the write tool.
func NewWriteToolDefinition(cwd string, o WriteToolOptions) extensions.ToolDefinition {
	ops := o.Operations
	if ops == nil {
		ops = localWriteOperations{}
	}
	return extensions.ToolDefinition{
		Name:                "write",
		Label:               "write",
		Description:         "Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories.",
		PromptSnippet:       "Create or overwrite files",
		PromptGuidelines:    []string{"Use write only for new files or complete rewrites."},
		Annotations:         destructive(),
		Parameters:          writeSchema,
		ConstrainedSampling: preferJSONSchema,
		Execute: func(ctx context.Context, _ string, params map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
			path, _ := stringParam(params, "path")
			content, _ := stringParam(params, "content")
			if len(content) > MaxWriteBytes {
				return agent.AgentToolResult{}, fmt.Errorf("Content is %s, more than write's limit of %s.", FormatSize(len(content)), FormatSize(MaxWriteBytes))
			}
			absolutePath, err := ResolveToCwd(path, cwdOf(ec, cwd))
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			return WithFileMutationQueue(absolutePath, func() (agent.AgentToolResult, error) {
				// Aborts are checked between steps, never in one, so the
				// queue stays locked while a step may still finish.
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				if err := ops.Mkdir(filepath.Dir(absolutePath)); err != nil {
					return agent.AgentToolResult{}, err
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				if err := ops.WriteFile(absolutePath, content); err != nil {
					return agent.AgentToolResult{}, err
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				return agent.TextResult("Successfully wrote to " + path), nil
			})
		},
	}
}

// writeFileAtomic replaces the file at path with content all at once: it
// writes a temporary file beside the file a symlink leads to, with the old
// file's mode, and renames it over that file.
func writeFileAtomic(path, content string) error {
	target, err := symlinkTarget(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	exists := err == nil
	switch {
	case exists && info.IsDir():
		return &fs.PathError{Op: "open", Path: path, Err: syscall.EISDIR}
	case exists && !info.Mode().IsRegular():
		return &fs.PathError{Op: "open", Path: path, Err: errors.New("not a regular file")}
	case !exists && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	suffix := make([]byte, 6)
	rand.Read(suffix)
	tmp := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+"."+hex.EncodeToString(suffix)+".tmp")
	// 0o666 less the umask, as a new file gets.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if exists {
		if err := f.Chmod(info.Mode().Perm()); err != nil {
			return err
		}
	}
	if _, err := f.WriteString(content); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	ok = true
	return nil
}

// symlinkTarget is the file path leads to through symlinks, which need
// not exist yet.
func symlinkTarget(path string) (string, error) {
	for range 255 {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		link, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		path = link
	}
	return "", &fs.PathError{Op: "open", Path: path, Err: errors.New("too many levels of symbolic links")}
}
