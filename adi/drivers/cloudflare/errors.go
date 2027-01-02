// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cloudflare

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/adi/sdk"
)

// Cloudflare's codes for the refusals the driver tells apart.
const (
	lockedRecord     = 1046
	invalidHeaders   = 6003
	invalidToken     = 9109
	missingRecord    = 81044
	zoneFull         = 81045
	besideAddress    = 81053
	besideCNAME      = 81054
	besideNS         = 81056
	existingRecord   = 81057
	identicalRecord  = 81058
	invalidTokenText = "Invalid access token"
)

// lost is a call that ended with no answer, or with part of one.
type lost struct{ error }

// refusal is Cloudflare's answer to a call it did not carry out.
type refusal struct {
	status  int
	reasons []reason
	// wait is how many seconds Cloudflare asks to wait, or empty.
	wait string
}

type reason struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Chain   []reason `json:"error_chain"`
}

func (r *refusal) Error() string {
	var said []string
	for _, reason := range r.reasons {
		said = append(said, fmt.Sprintf("%s (%d)", strings.TrimSuffix(reason.Message, "."), reason.Code))
		for _, cause := range reason.Chain {
			said = append(said, fmt.Sprintf("%s (%d)", strings.TrimSuffix(cause.Message, "."), cause.Code))
		}
	}
	if len(said) == 0 {
		said = []string{fmt.Sprintf("%s (HTTP %d)", http.StatusText(r.status), r.status)}
	}
	return strings.Join(said, ": ")
}

func (r *refusal) has(codes ...int) bool {
	return slices.ContainsFunc(r.reasons, func(reason reason) bool { return slices.Contains(codes, reason.Code) })
}

// refusesToken says whether Cloudflare does not know the token. It gives invalidToken for a missing right too.
func (r *refusal) refusesToken() bool {
	return r.status == http.StatusUnauthorized || r.has(invalidHeaders) ||
		slices.ContainsFunc(r.reasons, func(reason reason) bool {
			return reason.Code == invalidToken && strings.Contains(reason.Message, invalidTokenText)
		})
}

func (r *refusal) code() sdk.Code {
	switch {
	case r.status == http.StatusTooManyRequests, r.status == http.StatusRequestTimeout, r.status >= http.StatusInternalServerError:
		return sdk.Unavailable
	case r.refusesToken():
		return sdk.Unauthenticated
	case r.has(zoneFull):
		return sdk.Internal
	case r.has(lockedRecord, missingRecord, besideAddress, besideCNAME, besideNS, existingRecord, identicalRecord):
		return sdk.Conflict
	case r.status == http.StatusForbidden:
		return sdk.PermissionDenied
	case r.status == http.StatusNotFound:
		return sdk.NotFound
	case r.status == http.StatusBadRequest, r.status == http.StatusRequestEntityTooLarge, r.status == http.StatusUnprocessableEntity:
		return sdk.InvalidArgument
	}
	return sdk.Internal
}

// advice is what to do about a refusal, or empty.
func (r *refusal) advice() string {
	switch {
	case r.status == http.StatusTooManyRequests && r.wait != "":
		return "; Cloudflare takes calls again in " + r.wait + " seconds"
	case r.has(zoneFull):
		return "; the zone holds as many records as its plan allows, 200 on a Free zone: delete some, or change the plan"
	case r.has(lockedRecord):
		return "; " + lockedAdvice
	case r.code() == sdk.PermissionDenied:
		return "; the token needs Zone Read and DNS Edit on the zone"
	}
	return ""
}

const lockedAdvice = "a Cloudflare service, such as Email Routing, locks the record: change it in that service"

// failed turns a call's error into the protocol's, naming what the call was for.
func failed(err error, format string, args ...any) error {
	doing := fmt.Sprintf(format, args...)
	var refused *refusal
	if errors.As(err, &refused) {
		return sdk.Errorf(refused.code(), "%s: %v%s", doing, refused, refused.advice())
	}
	if _, isLost := errors.AsType[lost](err); isLost {
		return sdk.Errorf(sdk.Unavailable, "%s: %v", doing, err)
	}
	return sdk.Errorf(sdk.Internal, "%s: %v", doing, err)
}
