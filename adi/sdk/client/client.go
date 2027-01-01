// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package client reaches ADI drivers. Each function gives a connection for adiv1.NewDriverClient, and every error of a
// call on it is an *sdk.Error.
package client

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// Exec runs a driver's executable, once for each operation.
func Exec(executable string) grpc.ClientConnInterface { return ExecBy((*exec.Cmd).Run, executable) }

// ExecBy is Exec whose every process run runs, as (*exec.Cmd).Run does.
func ExecBy(run func(*exec.Cmd) error, executable string) grpc.ClientConnInterface {
	return execConn{run: run, executable: executable}
}

// Dial reaches a driver's gRPC Unix socket: a call started after the driver is seen to go waits for it, one already sent fails Unavailable.
func Dial(socket string) (*grpc.ClientConn, error) {
	return grpc.NewClient("unix:"+socket,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff:           backoff.Config{BaseDelay: 100 * time.Millisecond, Multiplier: 1.6, Jitter: 0.2, MaxDelay: time.Second},
			MinConnectTimeout: time.Second,
		}),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(sdk.MaxMessage), grpc.WaitForReady(true)),
		grpc.WithUnaryInterceptor(func(ctx context.Context, method string, request, reply any, conn *grpc.ClientConn, invoke grpc.UnaryInvoker, options ...grpc.CallOption) error {
			if err := invoke(ctx, method, request, reply, conn, options...); err != nil {
				return sdk.AsError(err)
			}
			return nil
		}))
}

// InProcess calls a Go driver with no transport, for a test whose provider is a fake in the same process.
func InProcess(driver sdk.Driver) grpc.ClientConnInterface {
	return processConn{server: sdk.NewServer(driver)}
}

type processConn struct {
	noStreams
	server adiv1.DriverServer
}

func (c processConn) Invoke(ctx context.Context, method string, request, reply any, _ ...grpc.CallOption) error {
	for _, m := range adiv1.Driver_ServiceDesc.Methods {
		if m.MethodName != path.Base(method) {
			continue
		}
		response, err := m.Handler(c.server, ctx, func(into any) error {
			proto.Merge(into.(proto.Message), request.(proto.Message))
			return nil
		}, nil)
		if err != nil {
			return err
		}
		proto.Merge(reply.(proto.Message), response.(proto.Message))
		return nil
	}
	return sdk.Errorf(sdk.Unsupported, "there is no method %s", method)
}

type noStreams struct{}

func (noStreams) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, sdk.Errorf(sdk.Unsupported, "ADI has no streams")
}

// execConn carries the generated client's calls over the exec transport.
type execConn struct {
	noStreams
	run        func(*exec.Cmd) error
	executable string
}

func (c execConn) Invoke(ctx context.Context, method string, request, reply any, _ ...grpc.CallOption) error {
	operation := sdk.Operation(path.Base(method))
	input, err := protojson.Marshal(request.(proto.Message))
	if err != nil {
		return sdk.Errorf(sdk.InvalidArgument, "%s: the request can't be written as JSON", operation)
	}
	var stdout, stderr bytes.Buffer
	command := exec.CommandContext(ctx, c.executable, operation)
	command.Stdin, command.Stdout, command.Stderr = bytes.NewReader(input), &stdout, &stderr
	command.WaitDelay = time.Second
	err = c.run(command)
	if ctx.Err() != nil {
		return sdk.AsError(ctx.Err())
	}
	lenient := protojson.UnmarshalOptions{DiscardUnknown: true}
	var exited *exec.ExitError
	switch {
	case errors.As(err, &exited):
		failure := &adiv1.Error{}
		if lenient.Unmarshal(stdout.Bytes(), failure) == nil && failure.GetCode() != "" {
			return sdk.FromProto(failure)
		}
		return sdk.Errorf(sdk.Internal, "%s %s: %v, with no ADI error: %s", c.executable, operation, err, lastLine(stderr.String()))
	case err != nil:
		return sdk.Errorf(sdk.Internal, "%s %s: %v", c.executable, operation, err)
	}
	if lenient.Unmarshal(stdout.Bytes(), reply.(proto.Message)) != nil {
		return sdk.Errorf(sdk.Internal, "%s %s: its output is not the operation's JSON", c.executable, operation)
	}
	return nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
