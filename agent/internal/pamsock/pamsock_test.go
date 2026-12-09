package pamsock

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os/user"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/server"
)

type fake struct{ res server.Result }

func (f fake) Request(context.Context, time.Duration) server.Result { return f.res }

func ask(t *testing.T, path, line string) string {
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, line)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	reply, _ := bufio.NewReader(c).ReadString('\n')
	return reply
}

func TestProtocol(t *testing.T) {
	u, _ := user.Current()
	for _, tc := range []struct {
		res  server.Result
		line string
		want string
	}{
		{server.Result{Status: "OK"}, "UNLOCK " + u.Username + " 5\n", "OK\n"},
		{server.Result{Status: "DENY", Reason: "denied on phone"}, "UNLOCK " + u.Username + " 5\n", "DENY denied on phone\n"},
		{server.Result{Status: "UNAVAILABLE", Reason: "no phone connected"}, "UNLOCK " + u.Username + " 5\n", "UNAVAILABLE no phone connected\n"},
		{server.Result{Status: "OK"}, "UNLOCK someone-else 5\n", "UNAVAILABLE wrong user\n"},
		{server.Result{Status: "OK"}, "HELLO\n", "UNAVAILABLE bad request\n"},
	} {
		s := &Server{Path: filepath.Join(t.TempDir(), "pam.sock"), Unlock: fake{tc.res}, User: u.Username, Audit: audit.Nop{}}
		if err := s.Listen(); err != nil {
			t.Fatal(err)
		}
		go s.Serve()
		if got := ask(t, s.Path, tc.line); got != tc.want {
			t.Errorf("%q -> %q, want %q", tc.line, got, tc.want)
		}
		s.Close()
	}
}
