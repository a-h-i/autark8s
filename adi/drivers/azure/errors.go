// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	"github.com/a-h-i/autark8s/adi/sdk"
)

// entraError is the reason in a failed login's response.
var entraError = regexp.MustCompile(`AADSTS\d+: [^"\\\r\n]*`)

// failed turns a call's error into the protocol's, naming what the call was for.
func failed(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	doing := fmt.Sprintf(format, args...)
	var token tokenFileError
	if errors.As(err, &token) {
		return sdk.Errorf(sdk.InvalidArgument, "%s: %v", doing, token)
	}
	var login *azidentity.AuthenticationFailedError
	var response *azcore.ResponseError
	switch {
	case errors.As(err, &login):
		if login.RawResponse == nil || isTemporary(login.RawResponse.StatusCode) {
			return sdk.Errorf(sdk.Unavailable, "%s: Microsoft Entra ID can't log the service principal in for now", doing)
		}
		reason := entraError.FindString(err.Error())
		if reason == "" {
			reason = http.StatusText(login.RawResponse.StatusCode)
		}
		return sdk.Errorf(sdk.Unauthenticated, "%s: Microsoft Entra ID refused the service principal: %s", doing, reason)
	case errors.As(err, &response):
		return sdk.Errorf(code(response), "%s: %s", doing, reason(response))
	}
	return sdk.Errorf(sdk.Unavailable, "%s: %v", doing, err)
}

func code(response *azcore.ResponseError) sdk.Code {
	switch response.ErrorCode {
	case "ResourceGroupNotFound", "SubscriptionNotFound", "InvalidSubscriptionId":
		return sdk.InvalidArgument
	}
	switch status := response.StatusCode; {
	case isTemporary(status):
		return sdk.Unavailable
	case status == http.StatusUnauthorized:
		return sdk.Unauthenticated
	case status == http.StatusForbidden:
		return sdk.PermissionDenied
	case status == http.StatusNotFound:
		return sdk.NotFound
	case status == http.StatusConflict, status == http.StatusPreconditionFailed:
		return sdk.Conflict
	case status == http.StatusBadRequest:
		return sdk.InvalidArgument
	}
	return sdk.Internal
}

func isTemporary(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= http.StatusInternalServerError
}

// reason is Azure's own code and message, and how long it asks to wait.
func reason(response *azcore.ResponseError) string {
	type message struct {
		Message string `json:"message"`
	}
	var body struct {
		message
		Error message `json:"error"`
	}
	said := fmt.Sprintf("%s (HTTP %d)", response.ErrorCode, response.StatusCode)
	if response.RawResponse != nil {
		if text, err := runtime.Payload(response.RawResponse); err == nil && json.Unmarshal(text, &body) == nil {
			if given := cmp.Or(body.Error.Message, body.Message); given != "" {
				said = response.ErrorCode + ": " + given
			}
		}
	}
	if wait := retryAfter(response.RawResponse); wait > 0 {
		said += fmt.Sprintf(" (Azure asks to wait %s)", wait)
	}
	return said
}

func isNotFound(err error) bool {
	failure := sdk.AsError(err)
	return failure != nil && failure.Code == sdk.NotFound
}
