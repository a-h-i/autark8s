// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// NetNS is a network namespace a caller sent the descriptor of.
type NetNS struct {
	File  *os.File
	Inode uint64
	// Owner is the user who made the user namespace it belongs to.
	Owner uint32
}

// openNetNS reads what a descriptor is of, and refuses any that is not a network namespace other than the daemon's own.
// It reads the descriptor's name first: a call on another kind of file could wait on its file system.
func openNetNS(file *os.File) (NetNS, error) {
	refused := fail(protocol.CodeRefused, "the descriptor sent with the request is not a network namespace of yours")
	fd := int(file.Fd())
	name, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil {
		return NetNS{}, err
	}
	var fs unix.Statfs_t
	if !strings.HasPrefix(name, "net:[") || unix.Fstatfs(fd, &fs) != nil || fs.Type != unix.NSFS_MAGIC {
		return NetNS{}, refused
	}
	if kind, err := unix.IoctlRetInt(fd, unix.NS_GET_NSTYPE); err != nil || kind != unix.CLONE_NEWNET {
		return NetNS{}, refused
	}
	var held, own unix.Stat_t
	if err := errors.Join(unix.Fstat(fd, &held), unix.Stat("/proc/self/ns/net", &own)); err != nil {
		return NetNS{}, err
	}
	if held.Ino == own.Ino {
		return NetNS{}, refused
	}
	user, err := unix.IoctlRetInt(fd, unix.NS_GET_USERNS)
	if err != nil {
		return NetNS{}, refused
	}
	defer unix.Close(user)
	owner, err := unix.IoctlGetUint32(user, unix.NS_GET_OWNER_UID)
	if err != nil {
		return NetNS{}, err
	}
	return NetNS{File: file, Inode: held.Ino, Owner: owner}, nil
}

// receivingListener accepts connections that keep the first descriptor their caller sends.
type receivingListener struct{ net.Listener }

func (l receivingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if socket, ok := conn.(*net.UnixConn); ok {
		return &receivingConn{UnixConn: socket}, err
	}
	return conn, err
}

// receivingConn is a connection with the descriptor that came with its bytes, closed with it.
type receivingConn struct {
	*net.UnixConn
	mu     sync.Mutex
	file   *os.File
	closed bool
}

func (c *receivingConn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	control := make([]byte, syscall.CmsgSpace(4))
	n, size, _, _, err := c.UnixConn.ReadMsgUnix(b, control)
	if size > 0 {
		c.keep(control[:size])
	}
	return max(n, 0), err
}

// keep holds the first descriptor a connection brings, and closes every other.
func (c *receivingConn) keep(control []byte) {
	messages, err := syscall.ParseSocketControlMessage(control)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, message := range messages {
		fds, _ := syscall.ParseUnixRights(&message)
		for _, fd := range fds {
			if c.file != nil || c.closed {
				_ = syscall.Close(fd)
				continue
			}
			c.file = os.NewFile(uintptr(fd), "passed")
		}
	}
}

// take hands over the descriptor the connection brought, which the caller closes, or nil.
func (c *receivingConn) take() *os.File {
	c.mu.Lock()
	defer c.mu.Unlock()
	file := c.file
	c.file = nil
	return file
}

func (c *receivingConn) Close() error {
	if file := c.take(); file != nil {
		_ = file.Close()
	}
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return c.UnixConn.Close()
}
