// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestAUnitStartsAgainAfterItWasKilledWithOthersBoundToIt(t *testing.T) {
	if exec.Command("systemctl", "--user", "show-environment").Run() != nil {
		t.Skip("no systemd user session")
	}
	ctx := context.Background()
	for name, c := range map[string]struct {
		script string
		wait   time.Duration
	}{
		"one that still stops":      {`trap "sleep 1; exit 0" TERM; sleep 300 & wait`, 0},
		"one that fails as it ends": {`trap "sleep 1; exit 3" TERM; sleep 300 & wait`, 0},
		"one that failed":           {`trap "exit 3" TERM; sleep 300 & wait`, time.Second},
		"one that ended":            {`exec sleep 300`, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			holder := fmt.Sprintf("autark8s-dev-test-holder-%d.service", os.Getpid())
			bound := fmt.Sprintf("autark8s-dev-test-bound-%d.service", os.Getpid())
			t.Cleanup(func() {
				_ = Systemd{}.Kill(ctx, bound)
				_ = Systemd{}.Kill(ctx, holder)
			})
			hold := []string{"sleep", "300"}
			if err := transient(ctx, holder, "A test", nil, hold); err != nil {
				t.Fatal(err)
			}
			if err := transient(ctx, bound, "A test", Entry{Unit: holder}.bound(), []string{"sh", "-c", c.script}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)
			if err := exec.Command("systemctl", "--user", "kill", "--signal=SIGKILL", "--", holder).Run(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100*time.Millisecond + c.wait)
			if err := clearBound(ctx, holder); err != nil {
				t.Fatal(err)
			}
			if err := transient(ctx, holder, "A test", nil, hold); err != nil {
				t.Fatal(err)
			}
		})
	}
}
