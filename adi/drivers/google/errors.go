// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"google.golang.org/api/googleapi"

	"github.com/a-h-i/autark8s/adi/sdk"
)

// failed turns a call's error into the protocol's, naming what the call was for.
func failed(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	doing := fmt.Sprintf(format, args...)
	var answer *googleapi.Error
	if errors.As(err, &answer) {
		return sdk.Errorf(code(answer), "%s: %s", doing, said(answer))
	}
	failure := *sdk.AsError(asProtocol(err))
	failure.Message = doing + ": " + failure.Message
	return &failure
}

// asProtocol takes a call that got no answer for unavailable, unless its login says why.
func asProtocol(err error) error {
	var known *sdk.Error
	if errors.As(err, &known) {
		return known
	}
	return sdk.Errorf(sdk.Unavailable, "%v", err)
}

func code(answer *googleapi.Error) sdk.Code {
	switch status := answer.Code; {
	case isTemporaryStatus(status), isRateLimit(answer):
		return sdk.Unavailable
	case status == http.StatusUnauthorized:
		return sdk.Unauthenticated
	case status == http.StatusForbidden:
		return sdk.PermissionDenied
	case status == http.StatusNotFound:
		return sdk.NotFound
	case status == http.StatusConflict, status == http.StatusPreconditionFailed, hasReason(answer, "cnameResourceRecordSetConflict"):
		return sdk.Conflict
	case status == http.StatusBadRequest, status == http.StatusRequestEntityTooLarge:
		return sdk.InvalidArgument
	}
	return sdk.Internal
}

func isTemporaryStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= http.StatusInternalServerError
}

// isRateLimit tells Cloud DNS's throttling, which it answers as forbidden.
func isRateLimit(err error) bool {
	return hasReason(err, "rateLimitExceeded") || hasReason(err, "userRateLimitExceeded")
}

func hasReason(err error, reason string) bool {
	var answer *googleapi.Error
	return errors.As(err, &answer) && slices.ContainsFunc(answer.Errors, func(item googleapi.ErrorItem) bool { return item.Reason == reason })
}

func hasStatus(err error, statuses ...int) bool {
	var answer *googleapi.Error
	return errors.As(err, &answer) && slices.Contains(statuses, answer.Code)
}

// said is Google's own message and reason.
func said(answer *googleapi.Error) string {
	text := answer.Message
	if text == "" {
		text = http.StatusText(answer.Code)
	}
	if len(answer.Errors) > 0 && answer.Errors[0].Reason != "" {
		return fmt.Sprintf("%s (%s)", text, answer.Errors[0].Reason)
	}
	return fmt.Sprintf("%s (HTTP %d)", text, answer.Code)
}

func is(err error, code sdk.Code) bool {
	failure := sdk.AsError(err)
	return failure != nil && failure.Code == code
}
