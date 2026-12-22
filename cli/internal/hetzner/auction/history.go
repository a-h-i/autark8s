// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type sightingKey struct {
	ID    int64
	Price float64
}

type history struct {
	path string
	seen map[sightingKey]bool
}

func loadHistory(dir string) (*history, error) {
	h := &history{filepath.Join(dir, "sightings.jsonl"), make(map[sightingKey]bool)}
	f, err := os.Open(h.path)
	if os.IsNotExist(err) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := bufio.NewReaderSize(f, 1<<20)
	for line := 1; ; line++ {
		raw, err := b.ReadSlice('\n')
		if err == io.EOF && len(raw) == 0 {
			return h, nil
		}
		if err != nil {
			return nil, fmt.Errorf("line %d incomplete: %w", line, err)
		}
		var key sightingKey
		if json.Unmarshal(raw, &key) != nil || key.ID <= 0 || key.Price <= 0 {
			return nil, fmt.Errorf("invalid sighting on line %d", line)
		}
		h.seen[key] = true
	}
}

func appendFile(path string, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(write(f), f.Close())
}

func (h *history) record(now time.Time, rows []listing) error {
	return appendFile(h.path, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		for _, s := range rows {
			key := sightingKey{s.ID, s.Price}
			if h.seen[key] {
				continue
			}
			record := struct {
				Seen string `json:"seen"`
				listing
			}{now.Format("2006-01-02T15:04:05"), s}
			if err := enc.Encode(record); err != nil {
				return err
			}
			h.seen[key] = true
		}
		return nil
	})
}

func (w *watcher) historyFailure(err error) {
	w.history = nil
	w.warn("sightings.jsonl recording disabled until restart, check permissions and repair incomplete lines: %v", err)
}

func (w *watcher) log(format string, args ...any) {
	if w.logFailed {
		return
	}
	text := Display(fmt.Sprintf(format, args...))
	err := appendFile(filepath.Join(w.dir, "watch.log"), func(dst io.Writer) error {
		_, err := fmt.Fprintln(dst, w.Now().Format(time.DateTime), text)
		return err
	})
	if err != nil {
		w.logFailed = true
		w.warn("watch.log disabled: %v", err)
	}
}
