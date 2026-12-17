// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package conformance

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// refusing fails its first calls with an error.
type refusing struct {
	grpc.ClientConnInterface
	failure *sdk.Error
	times   int
	calls   int
}

func (r *refusing) Invoke(context.Context, string, any, any, ...grpc.CallOption) error {
	if r.calls++; r.calls <= r.times {
		return r.failure
	}
	return nil
}

func TestACallIsSentAgain(t *testing.T) {
	busy := sdk.Errorf(sdk.Unavailable, "busy")
	forGood := sdk.Errorf(sdk.Unavailable, "down")
	forGood.Retryable = false
	changed := sdk.Errorf(sdk.Conflict, "changed")
	changed.Retryable = true
	const always = 1 << 20
	for name, tc := range map[string]struct {
		failure *sdk.Error
		times   int
		fails   bool
		least   int
		within  time.Duration
	}{
		"after an unavailable":                 {busy, 3, false, 4, 10 * time.Second},
		"until a stuck driver's time is up":    {busy, always, true, 10, resendFor},
		"never when the error says it is vain": {forGood, always, true, 1, 0},
		"never after another error":            {changed, always, true, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conn, start := &refusing{failure: tc.failure, times: tc.times}, time.Now()
				_, err := adiv1.NewDriverClient(patient{conn, t}).Version(t.Context(), &adiv1.VersionRequest{})
				if took := time.Since(start); (err != nil) != tc.fails || conn.calls < tc.least || took > tc.within {
					t.Errorf("got %v after %d calls in %s, want a failure %t, at least %d calls, within %s", err, conn.calls, took, tc.fails, tc.least, tc.within)
				}
			})
		})
	}
}
