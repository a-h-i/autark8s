// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/a-h-i/autark8s/adi/sdk"
)

// failed turns a call's error into the protocol's, naming what the call was for.
func failed(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	doing := fmt.Sprintf(format, args...)
	var file tokenFileError
	if errors.As(err, &file) {
		return sdk.Errorf(sdk.InvalidArgument, "%s: %v", doing, file)
	}
	var answer smithy.APIError
	if !errors.As(err, &answer) {
		if isLost(err) {
			return sdk.Errorf(sdk.Unavailable, "%s: %v", doing, err)
		}
		return sdk.Errorf(sdk.Internal, "%s: %v", doing, err)
	}
	var login loginError
	switch code := code(err, answer); {
	case errors.As(err, &login) && code != sdk.Unavailable:
		return sdk.Errorf(sdk.Unauthenticated, "%s: AWS refused to let the token take the role: %s", doing, reason(answer))
	case code == sdk.Unauthenticated:
		// AWS's message can quote the request's signed headers.
		return sdk.Errorf(code, "%s: AWS refused the credentials: %s", doing, answer.ErrorCode())
	default:
		return sdk.Errorf(code, "%s: %s", doing, reason(answer))
	}
}

// isLost says whether a call ended with no answer, or with part of one.
func isLost(err error) bool {
	var unsent *smithyhttp.RequestSendError
	var cut *smithy.DeserializationError
	return errors.As(err, &unsent) || errors.As(err, &cut) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func code(err error, answer smithy.APIError) sdk.Code {
	switch answer.ErrorCode() {
	case "InvalidClientTokenId", "SignatureDoesNotMatch", "InvalidSignatureException", "IncompleteSignature",
		"MissingAuthenticationToken", "UnrecognizedClientException", "ExpiredToken", "ExpiredTokenException":
		return sdk.Unauthenticated
	case "AccessDenied", "AccessDeniedException", "NotAuthorizedException":
		return sdk.PermissionDenied
	case "NoSuchHostedZone":
		return sdk.NotFound
	case "HostedZoneNotEmpty", "ConflictingDomainExists", "NoSuchEntity":
		return sdk.Conflict
	case "InvalidInput", "InvalidDomainName", "InvalidArgument", "InvalidChangeBatch", "ValidationError":
		return sdk.InvalidArgument
	case "ConcurrentModification", "EntityTemporarilyUnmodifiable", "IDPCommunicationError":
		return sdk.Unavailable
	}
	var response *awshttp.ResponseError
	if retry.IsErrorThrottles(retry.DefaultThrottles).IsErrorThrottle(err) == aws.TrueTernary ||
		errors.As(err, &response) && response.HTTPStatusCode() >= http.StatusInternalServerError {
		return sdk.Unavailable
	}
	return sdk.Internal
}

// reason is AWS's own code and message, or the messages of a refused batch.
func reason(answer smithy.APIError) string {
	message := answer.ErrorMessage()
	var batch *types.InvalidChangeBatch
	if errors.As(answer, &batch) && len(batch.Messages) > 0 {
		message = strings.Join(batch.Messages, " ")
	}
	if message == "" {
		return answer.ErrorCode()
	}
	return answer.ErrorCode() + ": " + message
}

// answered says whether AWS refused a call with one of its error codes.
func answered(err error, code string) bool {
	var answer smithy.APIError
	return errors.As(err, &answer) && answer.ErrorCode() == code
}

func isNotFound(err error) bool {
	failure := sdk.AsError(err)
	return failure != nil && failure.Code == sdk.NotFound
}
