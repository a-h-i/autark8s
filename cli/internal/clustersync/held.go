// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"bytes"
	"io"
	"sync"

	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// held keeps what a tool prints, to show it only where the tool fails.
type held struct {
	mu    sync.Mutex
	parts []part
}

type part struct {
	to   io.Writer
	text []byte
}

// heldStream is one stream of a held.
type heldStream struct {
	held *held
	to   io.Writer
}

// streams hold back what is written for out and errOut; they are one stream where those lead to one place.
func (h *held) streams(out, errOut io.Writer) (io.Writer, io.Writer) {
	first := &heldStream{h, out}
	if upgrade.SamePlace(out, errOut) {
		return first, first
	}
	return first, &heldStream{h, errOut}
}

func (s *heldStream) Write(p []byte) (int, error) {
	s.held.mu.Lock()
	defer s.held.mu.Unlock()
	s.held.parts = append(s.held.parts, part{s.to, bytes.Clone(p)})
	return len(p), nil
}

// show writes what was held, each part to its stream, in the order it came.
func (h *held) show() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.parts {
		_, _ = p.to.Write(p.text)
	}
	h.parts = nil
}
