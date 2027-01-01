// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// Files holds the texts of files, by path: each is read once, changed in memory, and all changes are saved together.
type Files struct {
	held map[string]*heldText
	// order is the paths that were changed, as they came.
	order []string
	// shared holds what several Files read, so that they read each file once; nil for one that reads for itself.
	shared *Files
}

// heldText is a file's text as it was read, and as it is to be; nil is no file.
type heldText struct{ was, now []byte }

// NewFiles holds no file yet.
func NewFiles() *Files { return &Files{held: map[string]*heldText{}} }

// Text is the file at path, with the changes that are not saved yet; the error of one that is not there is os.ErrNotExist.
func (f *Files) Text(path string) ([]byte, error) {
	held, ok := f.held[path]
	if !ok {
		raw, err := f.read(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		held = &heldText{raw, raw}
		f.held[path] = held
	}
	if held.now == nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: os.ErrNotExist}
	}
	return held.now, nil
}

func (f *Files) read(path string) ([]byte, error) {
	if f.shared != nil {
		return f.shared.Text(path)
	}
	return os.ReadFile(path)
}

// hold takes text as what was read of the file at path, unless the file is held already.
func (f *Files) hold(path string, text []byte) {
	if _, ok := f.held[path]; !ok {
		f.held[path] = &heldText{text, text}
	}
}

// Put plans the text of the file at path. One that was not read is taken for a new file, which Check refuses when it is there.
func (f *Files) Put(path string, text []byte) {
	if text == nil {
		text = []byte{}
	}
	f.plan(path, text)
}

// Remove plans that the file at path, which was read, goes.
func (f *Files) Remove(path string) { f.plan(path, nil) }

func (f *Files) plan(path string, text []byte) {
	held, ok := f.held[path]
	if !ok {
		held = &heldText{}
		f.held[path] = held
	}
	held.now = text
	if !slices.Contains(f.order, path) {
		f.order = append(f.order, path)
	}
}

func same(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

// Join takes in what other holds. It refuses a file that changed between the two reads, and one that the two change differently.
func (f *Files) Join(other *Files) error {
	for _, path := range slices.Sorted(maps.Keys(other.held)) {
		theirs := other.held[path]
		ours, both := f.held[path]
		switch {
		case !both:
			f.held[path] = &heldText{theirs.was, theirs.now}
		case !same(ours.was, theirs.was):
			return fmt.Errorf("%s changed during operation", path)
		case same(ours.now, ours.was):
			ours.now = theirs.now
		case !same(theirs.now, theirs.was) && !same(ours.now, theirs.now):
			return fmt.Errorf("%s would get two different texts", path)
		}
	}
	for _, path := range other.order {
		if !slices.Contains(f.order, path) {
			f.order = append(f.order, path)
		}
	}
	return nil
}

// Changes are the paths of what a Save would do.
func (f *Files) Changes() (s Saved) {
	for _, path := range f.order {
		switch held := f.held[path]; {
		case same(held.was, held.now):
		case held.was == nil:
			s.Created = append(s.Created, path)
		case held.now == nil:
			s.Removed = append(s.Removed, path)
		default:
			s.Changed = append(s.Changed, path)
		}
	}
	return s
}

// Dirty says there is a change to save.
func (f *Files) Dirty() bool { return !f.Changes().Empty() }

// Saved is the paths of the files a Save wrote or removed.
type Saved struct{ Created, Changed, Removed []string }

// Empty says it did nothing.
func (s Saved) Empty() bool { return len(s.Created)+len(s.Changed)+len(s.Removed) == 0 }

// Conflicts refuses a file to create that is there, and two to change that are one.
func (f *Files) Conflicts() error {
	planned := f.Changes()
	for _, path := range planned.Created {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s: %w", path, project.ErrExists)
		}
	}
	one, other, err := OneFile(slices.Concat(planned.Changed, planned.Removed)...)
	if err != nil {
		return err
	}
	if one != "" {
		return fmt.Errorf("%s and %s are the same file, and each needs its own change: make them two files", one, other)
	}
	return nil
}

// Check is what Save refuses, without writing: what Conflicts refuses, and a file that changed since it was read.
func (f *Files) Check() error {
	if err := f.Conflicts(); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(f.held)) {
		now, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		if err != nil || !same(now, f.held[path].was) {
			return errors.Join(fmt.Errorf("%s changed during operation", path), err)
		}
	}
	return nil
}

// Save writes the new files, then the changed ones, and then removes what goes, once it has checked them all; with nothing
// changed it writes nothing. With an error, Saved is what it did before that.
func (f *Files) Save() (Saved, error) {
	if err := f.Check(); err != nil {
		return Saved{}, err
	}
	return f.write(replace, os.Remove)
}

// Overwrite is Save over what was edited or removed since it was read: it refuses only what Conflicts refuses.
func (f *Files) Overwrite() (Saved, error) {
	if err := f.Conflicts(); err != nil {
		return Saved{}, err
	}
	change := func(path string, text []byte) error {
		err := replace(path, text)
		if errors.Is(err, os.ErrNotExist) {
			return project.WriteNew(path, text)
		}
		return err
	}
	remove := func(path string) error {
		if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return f.write(change, remove)
}

func (f *Files) write(change func(path string, text []byte) error, remove func(path string) error) (Saved, error) {
	var saved Saved
	planned := f.Changes()
	each := func(paths []string, done *[]string, do func(path string, text []byte) error) error {
		for _, path := range paths {
			held := f.held[path]
			if err := do(path, held.now); err != nil {
				return err
			}
			held.was = held.now
			if f.shared != nil {
				f.shared.held[path] = &heldText{held.now, held.now}
			}
			*done = append(*done, path)
		}
		return nil
	}
	if err := each(planned.Created, &saved.Created, project.WriteNew); err != nil {
		return saved, err
	}
	if err := each(planned.Changed, &saved.Changed, change); err != nil {
		return saved, err
	}
	return saved, each(planned.Removed, &saved.Removed, func(path string, _ []byte) error { return remove(path) })
}

// OneFile gives the first two of the paths that are one file, by a link of either kind, or nothing. A path without a file is passed over.
func OneFile(paths ...string) (one, other string, err error) {
	type file struct {
		path string
		info os.FileInfo
	}
	var seen []file
	for _, path := range paths {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		if i := slices.IndexFunc(seen, func(f file) bool { return os.SameFile(f.info, info) }); i >= 0 {
			return seen[i].path, path, nil
		}
		seen = append(seen, file{path, info})
	}
	return "", "", nil
}

// replace writes text to the file at path, or the one it links to, whole and with the mode it has.
func replace(path string, text []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	return atomicfile.Write(target, text, info.Mode().Perm())
}
