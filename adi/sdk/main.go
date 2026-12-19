// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"path"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unicode"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// MaxMessage is the largest gRPC message a driver and its caller take, in bytes.
const MaxMessage = 64 << 20

// stopTimeout bounds how long `serve` waits for running calls once it is told to stop.
const stopTimeout = 10 * time.Second

// probeTimeout bounds how long `probe` waits for the driver's answer.
const probeTimeout = 3 * time.Second

// Main runs a driver's command and exits: one operation over the exec transport, `serve` for gRPC, or `probe`, which
// asks the driver serving a socket for its version.
func Main(driver Driver) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, driver, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, driver Driver, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	name := "autark8s-dns-" + driver.Name
	if len(args) > 0 && (args[0] == "serve" || args[0] == "probe") {
		flags := flag.NewFlagSet(name+" "+args[0], flag.ContinueOnError)
		flags.SetOutput(stderr)
		socket := flags.String("socket", "", "the Unix socket the driver serves gRPC on")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *socket == "" || flags.NArg() > 0 {
			flags.Usage()
			return 2
		}
		var err error
		if args[0] == "serve" {
			err = serve(ctx, driver, *socket)
		} else {
			err = probe(ctx, *socket)
		}
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 1
		}
		return 0
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(stderr, "usage: %s <operation>, its request as JSON on stdin\n       %s serve --socket <path>\n       %s probe --socket <path>\n\noperations:\n", name, name, name)
		for _, method := range adiv1.Driver_ServiceDesc.Methods {
			fmt.Fprintf(stderr, "  %s\n", Operation(method.MethodName))
		}
		return 2
	}
	response, err := call(ctx, NewServer(driver), args[0], stdin)
	code := 0
	if err != nil {
		response, code = AsError(err).Proto(), 1
	}
	text, err := protojson.MarshalOptions{EmitDefaultValues: true}.Marshal(response)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	if _, err := fmt.Fprintf(stdout, "%s\n", text); err != nil {
		return 1
	}
	return code
}

// call runs one operation on the request in stdin.
func call(ctx context.Context, server adiv1.DriverServer, operation string, stdin io.Reader) (proto.Message, error) {
	decode := func(request any) error {
		message := request.(proto.Message)
		text, err := io.ReadAll(stdin)
		if err != nil {
			return Errorf(Internal, "reading stdin: %v", err)
		}
		if len(strings.TrimSpace(string(text))) == 0 {
			return nil
		}
		// The parser's error quotes its input, which holds credentials.
		if (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(text, message) != nil {
			return Errorf(InvalidArgument, "stdin is not a %s in the proto3 JSON mapping", message.ProtoReflect().Descriptor().Name())
		}
		return nil
	}
	for _, method := range adiv1.Driver_ServiceDesc.Methods {
		if Operation(method.MethodName) == operation {
			response, err := method.Handler(server, ctx, decode, nil)
			if err != nil {
				return nil, err
			}
			return response.(proto.Message), nil
		}
	}
	return nil, Errorf(Unsupported, "there is no operation %q", operation)
}

// Operation is the exec transport's name of a method of the schema: records-list for RecordsList.
func Operation(method string) string {
	var name strings.Builder
	for i, r := range method {
		if unicode.IsUpper(r) && i > 0 {
			name.WriteByte('-')
		}
		name.WriteRune(unicode.ToLower(r))
	}
	return name.String()
}

// probe asks the driver serving a socket for its version, as a container's liveness probe does.
func probe(ctx context.Context, socket string) error {
	conn, err := grpc.NewClient("unix:"+socket, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if _, err := adiv1.NewDriverClient(conn).Version(ctx, &adiv1.VersionRequest{}); err != nil {
		return fmt.Errorf("no answer on %s: %w", socket, err)
	}
	return nil
}

// serve answers gRPC on a Unix socket until ctx ends.
func serve(ctx context.Context, driver Driver, socket string) error {
	listener, err := listen(ctx, socket)
	if err != nil {
		return err
	}
	grpcServer := grpc.NewServer(grpc.MaxRecvMsgSize(MaxMessage), grpc.UnaryInterceptor(recovered))
	adiv1.RegisterDriverServer(grpcServer, NewServer(driver))
	served := make(chan error, 1)
	go func() { served <- grpcServer.Serve(listener) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	force := time.AfterFunc(stopTimeout, grpcServer.Stop)
	defer force.Stop()
	grpcServer.GracefulStop()
	return nil
}

// recovered turns a panic into an Internal error of its call. What the driver panicked with goes nowhere but a runtime
// error's text to the log, since it could hold a credential.
func recovered(ctx context.Context, request any, info *grpc.UnaryServerInfo, handle grpc.UnaryHandler) (response any, err error) {
	defer func() {
		cause := recover()
		if cause == nil {
			return
		}
		operation := Operation(path.Base(info.FullMethod))
		what := fmt.Sprintf("a %T", cause)
		if known, ok := cause.(runtime.Error); ok {
			what = known.Error()
		}
		log.Printf("%s panicked: %s\n%s", operation, what, debug.Stack())
		response, err = nil, Errorf(Internal, "the driver broke in %s; its log says where", operation)
	}()
	return handle(ctx, request)
}

// listen opens the socket for this user alone, over one that a stopped driver left behind.
func listen(ctx context.Context, socket string) (net.Listener, error) {
	info, err := os.Lstat(socket)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case info.Mode().Type() != fs.ModeSocket:
		return nil, fmt.Errorf("%s exists and is not a socket", socket)
	default:
		if conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket); err == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("another process serves %s", socket)
		}
		if err := os.Remove(socket); err != nil {
			return nil, err
		}
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}
