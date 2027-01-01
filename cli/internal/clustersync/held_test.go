// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWhatIsHeldBackIsShownInItsOrderOnItsStreams(t *testing.T) {
	var h held
	var out, errOut, both bytes.Buffer
	o, e := h.streams(&out, &errOut)
	_, _ = o.Write([]byte("a"))
	_, _ = e.Write([]byte("b"))
	_, _ = o.Write([]byte("c"))
	if out.Len()+errOut.Len() > 0 {
		t.Error("it is shown at once")
	}
	h.show()
	if out.String() != "ac" || errOut.String() != "b" {
		t.Errorf("out %q, err %q", &out, &errOut)
	}
	o, e = h.streams(&both, &both)
	_, _ = o.Write([]byte("1"))
	_, _ = e.Write([]byte("2"))
	_, _ = o.Write([]byte("3"))
	h.show()
	if both.String() != "123" || o != e {
		t.Errorf("one place for both has %q", &both)
	}
}

func TestTwoFilesOfOnePlaceAreHeldAsOneStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terminal")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	var h held
	if out, errOut := h.streams(open(), open()); out != errOut {
		t.Error("they are two streams, so the lines of a tool can change their order")
	}
}
