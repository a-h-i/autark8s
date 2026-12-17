// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/api/googleapi"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	firstPause   = 500 * time.Millisecond
	longestPause = 16 * time.Second
	// lastCall is how long before an operation's time limit the last retry may start.
	lastCall = 2 * time.Second
	maxTries = 10
)

// patience sends a call again after a failure that passes, while the operation's time limit allows it.
type patience struct{ next http.RoundTripper }

func (p patience) RoundTrip(request *http.Request) (*http.Response, error) {
	ctx, pause := request.Context(), firstPause
	for try := 1; ; try++ {
		response, err := p.next.RoundTrip(request)
		// Half of the pause is random, so that callers refused together don't come back together.
		wait := max(retryAfter(response), pause/2+rand.N(pause/2))
		if try == maxTries || isStalePolicy(request, response) || !passes(response, err) || !fits(ctx, wait) {
			return response, err
		}
		next := request.Clone(ctx)
		if request.GetBody != nil {
			body, bodyErr := request.GetBody()
			if bodyErr != nil {
				return response, err
			}
			next.Body = body
		}
		if response != nil {
			_ = response.Body.Close()
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
		request, pause = next, min(2*pause, longestPause)
	}
}

// isStalePolicy tells what Cloud DNS answers when a policy is no longer as it was read: the same write fails again.
func isStalePolicy(request *http.Request, response *http.Response) bool {
	return response != nil && response.StatusCode == http.StatusInternalServerError && strings.HasSuffix(request.URL.Path, ":setIamPolicy")
}

func sleep(ctx context.Context, pause time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pause):
		return nil
	}
}

func fits(ctx context.Context, wait time.Duration) bool {
	limit, limited := ctx.Deadline()
	return !limited || time.Until(limit) > wait+lastCall
}

// passes says whether the same call could succeed soon. It leaves the response's body to be read.
func passes(response *http.Response, err error) bool {
	if err != nil {
		return sdk.AsError(asProtocol(err)).Retryable
	}
	if isTemporaryStatus(response.StatusCode) {
		return true
	}
	if response.StatusCode != http.StatusForbidden {
		return false
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	response.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return true
	}
	return isRateLimit(googleapi.CheckResponse(&http.Response{StatusCode: response.StatusCode, Body: io.NopCloser(bytes.NewReader(body))}))
}

// retryAfter is how long a response asks to wait, or 0.
func retryAfter(response *http.Response) time.Duration {
	if response == nil {
		return 0
	}
	seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
	return time.Duration(seconds) * time.Second
}
