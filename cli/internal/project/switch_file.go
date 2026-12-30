// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// HeldFile is a file read to be replaced, only while it is still the one that was read.
type HeldFile struct {
	Path     string
	file     *os.File
	original []byte
	dir      string
}

// HoldFile reads the regular file at path, which has no other name, and holds it.
func HoldFile(path string) (*HeldFile, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		f.Close()
		return nil, fmt.Errorf("%s must be a regular file without hard links", path)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &HeldFile{Path: path, file: f, original: raw}, nil
}

func (f *HeldFile) Close() {
	f.file.Close()
	if f.dir != "" {
		os.Remove(f.dir)
	}
}

func (f *HeldFile) check(path string) error {
	current, err := HoldFile(path)
	if err != nil {
		return err
	}
	defer current.Close()
	before, err := f.file.Stat()
	if err != nil {
		return err
	}
	now, err := current.file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(before, now) || !bytes.Equal(f.original, current.original) {
		return fmt.Errorf("%s changed during operation", f.Path)
	}
	return nil
}

func (f *HeldFile) Prepare() error {
	if err := f.check(f.Path); err != nil {
		return err
	}
	if f.dir == "" {
		dir, err := os.MkdirTemp(filepath.Dir(f.Path), ".autark8s-vswitch-")
		if err != nil {
			return err
		}
		f.dir = dir
	}
	probe := filepath.Join(f.dir, "probe")
	if err := os.WriteFile(probe, nil, 0600); err != nil {
		return err
	}
	defer os.Remove(probe)
	link := filepath.Join(f.dir, "link")
	if err := os.Link(probe, link); err != nil {
		return err
	}
	return os.Remove(link)
}

func (f *HeldFile) replace(data []byte) error {
	if f.dir == "" {
		return errors.New("declaration was not prepared")
	}
	staged := filepath.Join(f.dir, "new")
	if data != nil {
		info, err := f.file.Stat()
		if err != nil {
			return err
		}
		defer os.Remove(staged)
		if err := os.WriteFile(staged, data, 0600); err != nil {
			return err
		}
		if err := os.Chmod(staged, info.Mode().Perm()); err != nil {
			return err
		}
	}
	if err := f.check(f.Path); err != nil {
		return err
	}
	old := filepath.Join(f.dir, "original")
	if err := os.Rename(f.Path, old); err != nil {
		return err
	}
	return f.finishClaim(old, staged, data != nil)
}

func (f *HeldFile) finishClaim(old, staged string, save bool) error {
	restore := func(cause error) error {
		if err := os.Link(old, f.Path); err != nil {
			return fmt.Errorf("%w, recover %s manually: %w", cause, old, err)
		}
		return errors.Join(cause, os.Remove(old))
	}
	if err := f.check(old); err != nil {
		return restore(err)
	}
	if save {
		if err := os.Link(staged, f.Path); err != nil {
			return restore(err)
		}
	}
	if err := os.Remove(old); err != nil {
		if !save {
			return restore(err)
		}
		return fmt.Errorf("saved %s, inspect %s: %w", f.Path, old, err)
	}
	return nil
}

func (f *HeldFile) Remove() error { return f.replace(nil) }

// Content is the file as it was read.
func (f *HeldFile) Content() []byte { return f.original }

// Write replaces the file with data, unless it changed since it was read.
func (f *HeldFile) Write(data []byte) error {
	if err := f.Prepare(); err != nil {
		return err
	}
	return f.replace(data)
}

// Unchanged refuses a file that changed since it was read.
func (f *HeldFile) Unchanged() error { return f.check(f.Path) }
