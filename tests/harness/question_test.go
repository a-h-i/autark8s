// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package harness

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlyYesPassesOnce(t *testing.T) {
	if err := Yes().Err(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		got  Answer
		want string
	}{
		{No("wrong boot"), "no: wrong boot"},
		{CouldNotAsk("access refused"), "could not ask: access refused"},
		{Permanent("unknown flag"), "could not ask: unknown flag"},
		{Answer{}, "missing answer"},
	} {
		if err := tc.got.Err(); err == nil || err.Error() != tc.want {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
}

func TestWaitRetriesMissingEvidenceAndNegativeAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		start := time.Now()
		answers := []Answer{CouldNotAsk("access refused"), No("old boot"), Yes()}
		err := Wait(ctx, time.Second, func(context.Context) Answer {
			if len(answers) == 0 {
				t.Fatal("asked again after yes")
			}
			answer := answers[0]
			answers = answers[1:]
			return answer
		})
		if err != nil || len(answers) != 0 || time.Since(start) != 2*time.Second {
			t.Fatalf("got %v after %v, want success after 2s", err, time.Since(start))
		}
	})
}

func TestWaitReportsLastAnswerAtDeadline(t *testing.T) {
	for _, tc := range []struct {
		last Answer
		want string
	}{
		{No("old boot"), "no: old boot"},
		{CouldNotAsk("access refused"), "could not ask: access refused"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
				defer cancel()
				attempts := 0
				err := Wait(ctx, time.Second, func(context.Context) Answer {
					attempts++
					if attempts == 1 {
						return No("node missing")
					}
					return tc.last
				})
				want := "context deadline exceeded (last answer: " + tc.want + ")"
				if attempts != 2 || !errors.Is(err, context.DeadlineExceeded) || err.Error() != want {
					t.Fatalf("got %v after %d attempts, want %q after two", err, attempts, want)
				}
			})
		})
	}
}

func TestWaitStopsOnPermanentFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	attempts := 0
	err := Wait(ctx, time.Millisecond, func(context.Context) Answer {
		attempts++
		return Permanent("tool missing")
	})
	if attempts != 1 || err == nil || err.Error() != "could not ask: tool missing" {
		t.Fatalf("got %v after %d attempts, want missing tool on first attempt", err, attempts)
	}
}

func TestWaitKeepsTheLastCompletedAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer cancel()
		first := true
		err := Wait(ctx, time.Second, func(ctx context.Context) Answer {
			if first {
				first = false
				return No("old boot")
			}
			<-ctx.Done()
			return CouldNotAsk("command stopped")
		})
		const want = "context deadline exceeded (last answer: no: old boot)"
		if !errors.Is(err, context.DeadlineExceeded) || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	})
}

func TestWaitRejectsLateSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		err := Wait(ctx, time.Second, func(ctx context.Context) Answer {
			<-ctx.Done()
			return Yes()
		})
		const want = "context deadline exceeded (yes arrived too late)"
		if !errors.Is(err, context.DeadlineExceeded) || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	})
}

func TestWaitRequiresABoundedActiveContextAndPositiveInterval(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	stopped, stop := context.WithCancel(ctx)
	stop()
	for _, tc := range []struct {
		ctx      context.Context
		interval time.Duration
		want     string
	}{
		{context.Background(), time.Second, "wait requires a deadline"},
		{ctx, 0, "wait requires a positive interval"},
		{stopped, time.Second, "context canceled"},
	} {
		err := Wait(tc.ctx, tc.interval, func(context.Context) Answer {
			t.Fatal("asked with invalid wait")
			return Yes()
		})
		if err == nil || err.Error() != tc.want {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
}
