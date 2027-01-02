// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command s3helper is the S3 service's live proof's hands. It prints no key. Usage:
//
//	s3helper get <url>                GET url with the system's roots and resolver, print the body; fail unless it answers 200
//	s3helper ports <address>          print each TCP port an address answers on
//	s3helper bind <address:port>      listen there as any program does; fail when it cannot
//	s3helper take <seconds> <address:port...>
//	                                  listen on each, also where the workstation does not hold the address, and print how
//	                                  many connections came to each address; fail when one came to another than the
//	                                  loopback's, or none to the loopback's
//	s3helper read <path...>           fail unless one of the paths, or a file below one, can be read
//	s3helper read-process <folder> <file>   print the PID from status before trying the file in that process directory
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
	"strings"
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
	case len(args) == 2 && args[0] == "bind":
		err = bind(args[1])
	case len(args) >= 3 && args[0] == "take":
		err = take(args[1], args[2:])
	case len(args) >= 2 && args[0] == "read":
		err = read(args[1:])
	case len(args) == 3 && args[0] == "read-process":
		err = readProcess(args[1], args[2])
	default:
		log.Print("usage: s3helper get <url> | ports <address> | bind <address:port> | take <seconds> <address:port...> | read <path...> | read-process <folder> <file>")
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

func bind(address string) error {
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return err
	}
	return listener.Close()
}

// listenAnywhere opens a TCP socket on an address, whether or not the workstation holds it.
func listenAnywhere(address string) (net.Listener, error) {
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var failed error
		err := raw.Control(func(fd uintptr) {
			failed = errors.Join(unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_FREEBIND, 1),
				unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1))
		})
		return errors.Join(err, failed)
	}}
	return config.Listen(context.Background(), "tcp4", address)
}

func take(seconds string, addresses []string) error {
	lasting, err := strconv.Atoi(seconds)
	if err != nil {
		return err
	}
	var mu sync.Mutex
	came := map[string]int{}
	for _, address := range addresses {
		listener, err := listenAnywhere(address)
		if err != nil {
			return err
		}
		fmt.Println("listening on", listener.Addr())
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				mu.Lock()
				came[conn.LocalAddr().(*net.TCPAddr).IP.String()]++
				mu.Unlock()
				_ = conn.Close()
			}
		}()
	}
	time.Sleep(time.Duration(lasting) * time.Second)
	mu.Lock()
	defer mu.Unlock()
	fmt.Println("connections by the address they came to:", came)
	for address := range came {
		if !net.ParseIP(address).IsLoopback() {
			return fmt.Errorf("a connection to %s came here", address)
		}
	}
	if len(came) == 0 {
		return errors.New("no connection came to the loopback either, so it is not shown that one would have")
	}
	return nil
}

func readProcess(folder, file string) error {
	status, err := os.ReadFile(filepath.Join(folder, "status"))
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(status), "\n") {
		if pid, ok := strings.CutPrefix(line, "Pid:"); ok {
			fmt.Println("pid", strings.TrimSpace(pid))
			return read([]string{filepath.Join(folder, file)})
		}
	}
	return errors.New("process status lacks PID")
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
