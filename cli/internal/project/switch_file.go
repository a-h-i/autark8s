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

type switchFile struct {
	Path     string
	file     *os.File
	original []byte
	dir      string
}

func openDeclaration(path string) (*switchFile, error) {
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
	return &switchFile{Path: path, file: f, original: raw}, nil
}

func (f *switchFile) Close() {
	f.file.Close()
	if f.dir != "" {
		os.Remove(f.dir)
	}
}

func (f *switchFile) check(path string) error {
	current, err := openDeclaration(path)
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

func (f *switchFile) Prepare() error {
	if err := f.check(f.Path); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(f.Path), ".autark8s-vswitch-")
	if err != nil {
		return err
	}
	f.dir = dir
	probe := filepath.Join(dir, "probe")
	if err := os.WriteFile(probe, nil, 0600); err != nil {
		return err
	}
	defer os.Remove(probe)
	link := filepath.Join(dir, "link")
	if err := os.Link(probe, link); err != nil {
		return err
	}
	return os.Remove(link)
}

func (f *switchFile) replace(data []byte) error {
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

func (f *switchFile) finishClaim(old, staged string, save bool) error {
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

func (f *switchFile) Remove() error { return f.replace(nil) }
