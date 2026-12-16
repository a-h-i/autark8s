// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestADetachThatFailsLeavesTheServerAttached(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "db", "198.51.100.10"))
	w.mustAttach(v.ID, s.ID)
	w.insides.failNext("Detach")
	if _, err := w.client.Detach(context.Background(), v.ID, s.ID); code(err) != protocol.CodeInternal || !strings.Contains(err.Error(), "namespace dev's network: bridge: failed") {
		t.Fatalf("detach: %v", err)
	}
	if shown := w.showServer(s.ID); len(shown.VSwitches) != 1 {
		t.Fatalf("the server shows %v", shown.VSwitches)
	}
}

func TestANotFoundFromTheNetworkDaemonFailsARequestThatIsNotARemoval(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "db", "198.51.100.10"))
	w.netd.refuse(&protocol.Error{Code: protocol.CodeNotFound, Message: "the link is gone"})
	_, attach := w.client.Attach(context.Background(), v.ID, s.ID)
	for what, err := range map[string]error{"attach": attach, "vswitch rm": w.client.RemoveVSwitch(context.Background(), v.ID)} {
		if code(err) != protocol.CodeNotFound || source(err) != protocol.SourceNetd {
			t.Fatalf("%s: %v", what, err)
		}
	}
	if kept := w.listVSwitches("dev"); len(kept) != 1 {
		t.Fatalf("the vSwitch the daemon still leads to is not kept: %+v", kept)
	}
}

func TestOnlyAnAnswerOtherThanInternalMadeNothing(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&protocol.Error{Code: protocol.CodeConflict, Source: protocol.SourceNetd}, true},
		{&protocol.Error{Code: protocol.CodeUnavailable, Source: protocol.SourceNetd}, true},
		{&protocol.Error{Code: protocol.CodeInternal, Source: protocol.SourceNetd}, false},
		{errors.New("the record could not be read"), false},
	} {
		if got := madeNothing(c.err); got != c.want {
			t.Errorf("madeNothing(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
