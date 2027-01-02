// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package harness

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Reasons appear in public reports. Supply only safe fields, never raw command output.
type Answer struct {
	kind   outcome
	reason string
}

type outcome int

const (
	yes outcome = iota + 1
	no
	unavailable
	permanent
)

func Yes() Answer                      { return Answer{kind: yes} }
func No(reason string) Answer          { return Answer{no, reason} }
func CouldNotAsk(reason string) Answer { return Answer{unavailable, reason} }
func Permanent(reason string) Answer   { return Answer{permanent, reason} }

func (a Answer) Err() error {
	switch a.kind {
	case yes:
		return nil
	case no:
		return errors.New("no: " + a.reason)
	case unavailable, permanent:
		return errors.New("could not ask: " + a.reason)
	default:
		return errors.New("missing answer")
	}
}

// Wait retries observations only. Each call must respect the shared deadline.
func Wait(ctx context.Context, interval time.Duration, ask func(context.Context) Answer) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return errors.New("wait requires a deadline")
	}
	if interval <= 0 {
		return errors.New("wait requires a positive interval")
	}

	var last error
	err := expired(ctx, deadline)
	for err == nil {
		answer := ask(ctx)
		if err = expired(ctx, deadline); err != nil {
			if answer.kind == yes {
				return fmt.Errorf("%w (yes arrived too late)", err)
			}
			if last == nil {
				last = answer.Err()
			}
			break
		}
		if answer.kind != no && answer.kind != unavailable {
			return answer.Err()
		}
		last = answer.Err()
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
		err = expired(ctx, deadline)
	}
	if last == nil {
		return err
	}
	return fmt.Errorf("%w (last answer: %v)", err, last)
}

// A deadline can pass before the timer that cancels the context gets to run.
func expired(ctx context.Context, deadline time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return nil
}
