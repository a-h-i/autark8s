// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed hetzner-auction-watch.example.toml
var sampleConfig []byte

func Init(out io.Writer, file string) error {
	path, err := configPath(file)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return initError(path, err)
	}
	tmp, err := os.CreateTemp(dir, ".auction-*")
	if err != nil {
		return initError(path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(sampleConfig); err != nil {
		tmp.Close()
		return initError(path, err)
	}
	if err := tmp.Close(); err != nil {
		return initError(path, err)
	}
	if err := os.Link(tmp.Name(), path); errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s: %w", path, os.ErrExist)
	} else if err != nil {
		return initError(path, err)
	}
	next := "autark8s hetzner auction list"
	if file != "" {
		next += " with the same --config path"
	}
	fmt.Fprintf(out, "Created %s\nReview the settings, then run %s.\n", path, next)
	fmt.Fprintln(out, `With order = "userscript", watch can press Order through the optional userscript.`)
	return nil
}

func initError(path string, err error) error {
	switch e := err.(type) {
	case *os.PathError:
		err = e.Err
	case *os.LinkError:
		err = e.Err
	}
	return fmt.Errorf("create %s: %w", path, err)
}
