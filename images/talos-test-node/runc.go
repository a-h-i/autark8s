// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Runs runc on a bundle whose oomScoreAdj is dropped: a user namespace may not lower the score.
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
)

func main() {
	for i, arg := range os.Args[:len(os.Args)-1] {
		if arg != "--bundle" {
			continue
		}
		path := filepath.Join(os.Args[i+1], "config.json")
		var spec map[string]any
		raw, err := os.ReadFile(path)
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err == nil && decoder.Decode(&spec) == nil {
			if process, ok := spec["process"].(map[string]any); ok {
				delete(process, "oomScoreAdj")
				if raw, err = json.Marshal(spec); err == nil {
					_ = os.WriteFile(path, raw, 0o600)
				}
			}
		}
	}
	panic(syscall.Exec("/usr/bin/runc.real", os.Args, os.Environ()))
}
