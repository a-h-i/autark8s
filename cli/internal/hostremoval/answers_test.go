// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"net"
	"testing"
)

func TestAMachineThatAcceptsOrRefusesAConnectionAnswers(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if !accepts(context.Background(), address) {
		t.Error("one that accepts does not answer")
	}
	listener.Close()
	if !accepts(context.Background(), address) {
		t.Error("one that refuses does not answer")
	}
	if accepts(context.Background(), "no address:22") {
		t.Error("nothing answers")
	}
}
