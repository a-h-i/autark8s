// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package wait

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestUntilChecksAtOnceAndPausesBetweenChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		tries := 0
		err := Until(t.Context(), time.Second, func() (bool, error) {
			tries++
			if tries == 3 {
				return true, nil
			}
			time.Sleep(time.Second)
			return false, errors.New("starting")
		})
		if err != nil || time.Since(start) != 4*time.Second {
			t.Fatalf("got %v after %s, want success after 4s", err, time.Since(start))
		}
	})
}

func TestUntilReportsTheLastReasonAtTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		start := time.Now()
		last := errors.New("still starting")
		err := Until(ctx, 2*time.Second, func() (bool, error) {
			if time.Now().Equal(start) {
				return false, errors.New("unreachable")
			}
			return false, last
		})
		if !errors.Is(err, last) || time.Since(start) != 3*time.Second {
			t.Fatalf("got %v after %s, want %v after 3s", err, time.Since(start), last)
		}
	})
}

func TestUntilStopsOnInterrupt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		time.AfterFunc(time.Second, cancel)
		err := Until(ctx, time.Minute, func() (bool, error) {
			return false, errors.New("unreachable")
		})
		if !errors.Is(err, context.Canceled) || time.Since(start) != time.Second {
			t.Fatalf("got %v after %s, want cancellation after 1s", err, time.Since(start))
		}
	})
}

func TestUntilKeepsTheLastCompleteAnswerWhenTheDeadlineCutsOffACheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		last := errors.New("connection refused")
		first := true
		err := Until(ctx, 2*time.Second, func() (bool, error) {
			if first {
				first = false
				return false, last
			}
			<-ctx.Done()
			return false, ctx.Err()
		})
		if !errors.Is(err, last) {
			t.Fatalf("got %v, want %v", err, last)
		}
	})
}
