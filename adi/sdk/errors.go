// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// Code is the kind of a failure, as the schema's Error lists them.
type Code string

const (
	Unsupported      Code = "unsupported"
	InvalidArgument  Code = "invalid-argument"
	Unauthenticated  Code = "unauthenticated"
	PermissionDenied Code = "permission-denied"
	NotFound         Code = "not-found"
	Conflict         Code = "conflict"
	Unavailable      Code = "unavailable"
	Internal         Code = "internal"
)

var grpcCodes = map[Code]codes.Code{
	Unsupported:      codes.Unimplemented,
	InvalidArgument:  codes.InvalidArgument,
	Unauthenticated:  codes.Unauthenticated,
	PermissionDenied: codes.PermissionDenied,
	NotFound:         codes.NotFound,
	Conflict:         codes.FailedPrecondition,
	Unavailable:      codes.Unavailable,
	Internal:         codes.Internal,
}

// Error is a failure as a driver reports it and a caller receives it, over either transport.
type Error struct {
	Code    Code
	Message string
	// Retryable says whether the same request could succeed later.
	Retryable bool
}

// Errorf makes an Error, retryable when its code is Unavailable.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Retryable: code == Unavailable}
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Proto is the error as the schema's message.
func (e *Error) Proto() *adiv1.Error {
	return &adiv1.Error{Code: string(e.Code), Message: e.Message, Retryable: e.Retryable}
}

// GRPCStatus is the error as the gRPC transport sends it.
func (e *Error) GRPCStatus() *status.Status {
	code, known := grpcCodes[e.Code]
	if !known {
		code = codes.Unknown
	}
	s := status.New(code, e.Message)
	if detailed, err := s.WithDetails(e.Proto()); err == nil {
		return detailed
	}
	return s
}

// FromProto is the Error a schema's message holds.
func FromProto(e *adiv1.Error) *Error {
	return &Error{Code: Code(e.GetCode()), Message: e.GetMessage(), Retryable: e.GetRetryable()}
}

// AsError is the Error in err's chain, or one that describes err. It is nil for a nil err.
func AsError(err error) *Error {
	var known *Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return known
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return Errorf(Unavailable, "stopped before it finished: %v", err)
	}
	if s, ok := status.FromError(err); ok {
		return fromStatus(s)
	}
	return Errorf(Internal, "%v", err)
}

func fromStatus(s *status.Status) *Error {
	for _, detail := range s.Details() {
		if e, ok := detail.(*adiv1.Error); ok {
			return FromProto(e)
		}
	}
	switch s.Code() {
	case codes.Unimplemented:
		return Errorf(Unsupported, "%s", s.Message())
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled:
		return Errorf(Unavailable, "%s", s.Message())
	}
	return Errorf(Internal, "%s", s.Message())
}
