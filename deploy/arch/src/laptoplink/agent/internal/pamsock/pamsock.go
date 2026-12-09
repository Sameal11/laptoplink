// Package pamsock serves the Unix socket that the PAM module talks to.
package pamsock

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/server"
)

// Requester is satisfied by *server.Unlocker.
type Requester interface {
	Request(ctx context.Context, timeout time.Duration) server.Result
}

type Server struct {
	Path     string
	Unlock   Requester
	User     string // the only user this agent serves
	Audit    audit.Logger
	listener net.Listener
}

func (s *Server) Listen() error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	os.Remove(s.Path) // stale socket from a crash
	old := syscall.Umask(0o177)
	l, err := net.Listen("unix", s.Path)
	syscall.Umask(old)
	if err != nil {
		return err
	}
	os.Chmod(s.Path, 0o600)
	s.listener = l
	return nil
}

func (s *Server) Close() {
	if s.listener != nil {
		s.listener.Close()
		os.Remove(s.Path)
	}
}

func (s *Server) Serve() error {
	for {
		c, err := s.listener.Accept()
		if err != nil {
			return err
		}
		go s.handle(c)
	}
}

// peerUID reads SO_PEERCRED. Only this user or root (the PAM stack) may ask.
func peerUID(c *net.UnixConn) (uint32, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	var uid uint32
	var gerr error
	if err := raw.Control(func(fd uintptr) {
		cred, e := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if e != nil {
			gerr = e
			return
		}
		uid = cred.Uid
	}); err != nil {
		return 0, err
	}
	return uid, gerr
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return
	}
	uid, err := peerUID(uc)
	if err != nil || (uid != 0 && int(uid) != os.Getuid()) {
		fmt.Fprint(c, "UNAVAILABLE bad peer\n")
		return
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReaderSize(io.LimitReader(c, 256), 256).ReadString('\n')
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	f := strings.Fields(line)
	if len(f) != 3 || f[0] != "UNLOCK" {
		fmt.Fprint(c, "UNAVAILABLE bad request\n")
		return
	}
	if f[1] != s.User {
		fmt.Fprint(c, "UNAVAILABLE wrong user\n")
		return
	}
	secs, err := strconv.Atoi(f[2])
	if err != nil || secs < 1 {
		secs = 10
	}
	if secs > 30 {
		secs = 30
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { io.Copy(io.Discard, c); cancel() }() // PAM gave up: stop waiting
	res := s.Unlock.Request(ctx, time.Duration(secs)*time.Second)
	if res.Reason != "" {
		fmt.Fprintf(c, "%s %s\n", res.Status, strings.ReplaceAll(res.Reason, "\n", " "))
	} else {
		fmt.Fprintf(c, "%s\n", res.Status)
	}
}
