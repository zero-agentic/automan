package tools

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
)

// walkEntry is an entry a walk reaches.
type walkEntry struct {
	// path is absolute; rel is relative to the walk's root, with slashes.
	path, rel string
	typ       fs.FileMode
}

func (e walkEntry) isDir() bool { return e.typ.IsDir() }

// walker walks a folder as fd and ripgrep do: hidden entries included,
// symlinks not followed, .git and node_modules left out, and what ignore
// files ignore skipped (.gitignore, .git/info/exclude and git's global
// excludes file). A repository inside the folder starts its own rules.
type walker struct {
	ctx context.Context
	// allGit applies .gitignore rules outside repositories too, as fd's
	// --no-require-git; ripgrep applies them only inside one.
	allGit bool
	// descend, when set, says whether to enter a folder.
	descend func(e walkEntry) bool
	// visit is told of each entry, in name order, a folder before what it
	// holds; false stops the walk.
	visit func(e walkEntry) bool
	// errs are the folders that could not be read.
	errs []error
}

// walk walks what root holds; false when visit or the context stopped it.
func (w *walker) walk(root string) bool {
	stack, inRepo := ancestorStack(root, w.allGit)
	return w.dir(root, "", stack, inRepo)
}

func (w *walker) dir(dir, rel string, stack ignoreStack, inRepo bool) bool {
	if w.ctx.Err() != nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		w.errs = append(w.errs, err)
		return true
	}
	for _, d := range entries {
		name := d.Name()
		if name == ".git" || name == "node_modules" {
			continue
		}
		e := walkEntry{path: filepath.Join(dir, name), rel: name, typ: d.Type()}
		if rel != "" {
			e.rel = rel + "/" + name
		}
		if stack.ignored(e.path, e.isDir()) {
			continue
		}
		if !w.visit(e) {
			return false
		}
		if !e.isDir() || w.descend != nil && !w.descend(e) {
			continue
		}
		childStack, childInRepo := stack, inRepo
		if isGitRepo(e.path) {
			childStack, childInRepo = repoStack(e.path), true
		}
		if childInRepo || w.allGit {
			childStack = childStack.with(readGitignore(filepath.Join(e.path, ".gitignore"), e.path))
		}
		if !w.dir(e.path, e.rel, childStack, childInRepo) {
			return false
		}
	}
	return true
}
