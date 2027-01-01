// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package terminal owns what the CLI writes to standard output and standard error. Nothing else names os.Stdout or os.Stderr:
// the lint:terminal-output task holds the CLI to it.
package terminal

import (
	"bytes"
	"io"
	"os"
	"sync"
	"unicode/utf8"

	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// Stdout and Stderr are the process's streams, which pass on no control character but a line break and a tab.
// They are one stream where both lead to one place: a program that is given both then has one pipe, and its lines keep their order.
var Stdout, Stderr = streams(os.Stdout, os.Stderr)

// Raw is the file under Stdout or Stderr, for a program that needs the terminal itself, a control character of our own, or a secret printed as it is.
// Any other writer is returned as it is.
func Raw(w io.Writer) io.Writer {
	if s, ok := w.(*stream); ok {
		return s.file
	}
	return w
}

// stream writes to file what printable shows. A carriage return before a line break is dropped, as ssh ends its lines with both.
type stream struct {
	mu   sync.Mutex
	file *os.File
	// held is the end of the last write that only the next one can tell the meaning of.
	held []byte
}

func streams(stdout, stderr *os.File) (out, errOut *stream) {
	out, errOut = &stream{file: stdout}, &stream{file: stderr}
	a, errA := stdout.Stat()
	b, errB := stderr.Stat()
	if errA == nil && errB == nil && os.SameFile(a, b) {
		return out, out
	}
	return out, errOut
}

func (s *stream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := append(s.held, p...)
	whole := len(text) - unfinished(text)
	s.held = bytes.Clone(text[whole:])
	shown := printable.Tabbed(string(bytes.ReplaceAll(text[:whole], []byte("\r\n"), []byte("\n"))))
	if _, err := io.WriteString(s.file, shown); err != nil {
		return 0, err
	}
	return len(p), nil
}

// unfinished is the length of a carriage return or a part of a character that text ends in.
func unfinished(text []byte) int {
	if bytes.HasSuffix(text, []byte("\r")) {
		return 1
	}
	for n := 1; n < utf8.UTFMax && n <= len(text); n++ {
		if last := text[len(text)-n:]; utf8.RuneStart(last[0]) {
			if utf8.FullRune(last) {
				return 0
			}
			return n
		}
	}
	return 0
}
