// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command s3helper is the S3 service's live proof's hands. It prints no key. Usage:
//
//	s3helper get <url>                GET url with the system's roots and resolver, print the body; fail unless it answers 200
//	s3helper ports <address>          print each TCP port an address answers on
//	s3helper take <address:port>      listen beside whoever listens there; fail when it cannot
//	s3helper read <path...>           fail unless one of the paths, or a file below one, can be read
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 2 && args[0] == "get":
		err = get(args[1])
	case len(args) == 2 && args[0] == "ports":
		ports(args[1])
	case len(args) == 2 && args[0] == "take":
		err = take(args[1])
	case len(args) >= 2 && args[0] == "read":
		err = read(args[1:])
	default:
		log.Print("usage: s3helper get <url> | ports <address> | take <address:port> | read <path...>")
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func get(url string) error {
	answer, err := (&http.Client{Timeout: 10 * time.Second}).Get(url)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if _, err := io.Copy(os.Stdout, answer.Body); err != nil {
		return err
	}
	if answer.StatusCode != http.StatusOK {
		return errors.New(answer.Status)
	}
	return nil
}

func ports(address string) {
	var open []int
	var mu sync.Mutex
	var wait sync.WaitGroup
	limit := make(chan struct{}, 500)
	for port := 1; port < 1<<16; port++ {
		limit <- struct{}{}
		wait.Go(func() {
			defer func() { <-limit }()
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(address, strconv.Itoa(port)), 2*time.Second)
			if err != nil {
				return
			}
			_ = conn.Close()
			mu.Lock()
			defer mu.Unlock()
			open = append(open, port)
		})
	}
	wait.Wait()
	slices.Sort(open)
	for _, port := range open {
		fmt.Println(port)
	}
}

func take(address string) error {
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var failed error
		err := raw.Control(func(fd uintptr) {
			failed = errors.Join(unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1),
				unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1))
		})
		return errors.Join(err, failed)
	}}
	listener, err := config.Listen(context.Background(), "tcp", address)
	if err != nil {
		return err
	}
	return listener.Close()
}

func read(paths []string) error {
	var last error
	for _, path := range paths {
		err := filepath.WalkDir(path, func(at string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			file, err := os.Open(at)
			if err != nil {
				return err
			}
			defer file.Close()
			if _, err := file.Read(make([]byte, 1)); err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			fmt.Println("read", at)
			return nil
		})
		if err == nil {
			return nil
		}
		last = err
		fmt.Println(err)
	}
	return last
}
