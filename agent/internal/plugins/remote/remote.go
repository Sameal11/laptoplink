// Package remote carries a VNC tunnel and a pseudo-terminal shell over the authenticated gRPC channel.
package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
	"github.com/Sameal11/laptoplink/agent/internal/config"
)

const maxShells = 2

type Plugin struct {
	pb.UnimplementedRemoteServer
	VNCAddr      string
	PasswordFile string
	ShellPath    string // empty = $SHELL or /bin/bash
	Audit        audit.Logger
	ManageVNC    bool
	// Grdctl runs `grdctl <args>`; replaced in tests.
	Grdctl func(args ...string) error

	mu       sync.Mutex
	shells   int
	desktops int
}

func runGrdctl(args ...string) error {
	out, err := exec.Command("grdctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("grdctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// acquireVNC switches the VNC server on for a desktop session (reference counted).
func (p *Plugin) acquireVNC() error {
	if !p.ManageVNC {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.desktops == 0 {
		if err := p.Grdctl("vnc", "enable"); err != nil {
			return err
		}
	}
	p.desktops++
	return nil
}

func (p *Plugin) releaseVNC() {
	if !p.ManageVNC {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.desktops--
	if p.desktops == 0 {
		p.Grdctl("vnc", "disable")
	}
}

// DisableVNC closes the VNC server; the agent calls it at start and at exit.
func (p *Plugin) DisableVNC() {
	if p.ManageVNC {
		p.Grdctl("vnc", "disable")
	}
}

func (p *Plugin) dialVNC() (net.Conn, error) {
	var err error
	for i := 0; i < 24; i++ { // the server needs a moment to start after `vnc enable`
		var c net.Conn
		if c, err = net.DialTimeout("tcp", p.VNCAddr, time.Second); err == nil {
			return c, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return nil, err
}

func New(c config.RemoteConfig, passwordFile string, al audit.Logger) *Plugin {
	return &Plugin{VNCAddr: c.VNCAddr, PasswordFile: passwordFile, ShellPath: c.Shell, Audit: al, ManageVNC: c.ManageVNC, Grdctl: runGrdctl}
}

func (p *Plugin) Name() string                     { return "remote" }
func (p *Plugin) Permission() string               { return "remote" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterRemoteServer(s, p) }

func (p *Plugin) log(ctx context.Context, action, result, detail string) {
	d, _ := authctx.Device(ctx)
	p.Audit.Log(audit.Event{Kind: audit.Remote, DeviceID: d.ID, Action: action, Result: result, Detail: detail})
}

// ---- desktop (VNC tunnel) ----

func (p *Plugin) Desktop(stream grpc.BidiStreamingServer[pb.TunnelIn, pb.DesktopOut]) error {
	ctx := stream.Context()
	pw, err := os.ReadFile(p.PasswordFile)
	if err != nil {
		p.log(ctx, "desktop", "no password file", "")
		return status.Error(codes.FailedPrecondition, "remote desktop is not set up: run `agentctl remote setup` on the laptop")
	}
	if err := p.acquireVNC(); err != nil {
		p.log(ctx, "desktop", "cannot start vnc", err.Error())
		return status.Error(codes.Unavailable, "cannot start the VNC server: "+err.Error())
	}
	defer p.releaseVNC()
	conn, err := p.dialVNC()
	if err != nil {
		p.log(ctx, "desktop", "vnc unreachable", p.VNCAddr)
		return status.Error(codes.Unavailable, "the VNC server is not running: run `agentctl remote setup` and log in to GNOME")
	}
	defer conn.Close()
	p.log(ctx, "desktop", "open", "")
	defer p.log(ctx, "desktop", "closed", "")

	if err := stream.Send(&pb.DesktopOut{Msg: &pb.DesktopOut_Password{Password: strings.TrimSpace(string(pw))}}); err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	go func() { // laptop -> phone
		buf := make([]byte, 64<<10)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if serr := stream.Send(&pb.DesktopOut{Msg: &pb.DesktopOut_Data{Data: append([]byte(nil), buf[:n]...)}}); serr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		done <- struct{}{}
	}()
	go func() { // phone -> laptop
		for {
			m, err := stream.Recv()
			if err != nil {
				break
			}
			if _, err := conn.Write(m.GetData()); err != nil {
				break
			}
		}
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	conn.Close()
	return nil
}

// ---- shell ----

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

type winsize struct{ rows, cols, x, y uint16 }

func openPTY(rows, cols uint16) (master, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	fail := func(e error) (*os.File, *os.File, error) { master.Close(); return nil, nil, e }
	unlock := int32(0)
	if err := ioctl(master.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		return fail(err)
	}
	var n uint32
	if err := ioctl(master.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		return fail(err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return fail(err)
	}
	ws := winsize{rows: rows, cols: cols}
	ioctl(master.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
	return master, slave, nil
}

func clamp(v uint32, def, lo, hi uint16) uint16 {
	if v == 0 {
		return def
	}
	if v < uint32(lo) {
		return lo
	}
	if v > uint32(hi) {
		return hi
	}
	return uint16(v)
}

func (p *Plugin) shellPath() string {
	if p.ShellPath != "" {
		return p.ShellPath
	}
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/bash"
}

func (p *Plugin) Shell(stream grpc.BidiStreamingServer[pb.ShellIn, pb.ShellOut]) error {
	ctx := stream.Context()
	first, err := stream.Recv()
	if err != nil || first.GetStart() == nil {
		return status.Error(codes.InvalidArgument, "first message must be start")
	}
	st := first.GetStart()
	p.mu.Lock()
	if p.shells >= maxShells {
		p.mu.Unlock()
		return status.Error(codes.ResourceExhausted, "too many open terminals")
	}
	p.shells++
	p.mu.Unlock()
	defer func() { p.mu.Lock(); p.shells--; p.mu.Unlock() }()

	master, slave, err := openPTY(clamp(st.GetRows(), 24, 5, 500), clamp(st.GetCols(), 80, 20, 500))
	if err != nil {
		return status.Error(codes.Internal, "cannot open a terminal")
	}
	defer master.Close()
	home, _ := os.UserHomeDir()
	cmd := exec.Command(p.shellPath(), "-i")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "TERM=dumb")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		slave.Close()
		return status.Error(codes.Internal, "cannot start the shell")
	}
	slave.Close()
	p.log(ctx, "shell", "open", p.shellPath())

	killed := make(chan struct{})
	kill := func() {
		select {
		case <-killed:
		default:
			close(killed)
			syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	defer kill()

	go func() { // phone -> shell
		for {
			m, err := stream.Recv()
			if err != nil {
				kill()
				return
			}
			if d := m.GetData(); len(d) > 0 {
				if _, err := master.Write(d); err != nil {
					return
				}
			}
		}
	}()
	go func() { <-ctx.Done(); kill() }()

	buf := make([]byte, 16<<10)
	for { // shell -> phone; ends with EIO when the shell exits
		n, err := master.Read(buf)
		if n > 0 {
			if serr := stream.Send(&pb.ShellOut{Data: append([]byte(nil), buf[:n]...)}); serr != nil {
				break
			}
		}
		if err != nil {
			break
		}
	}
	code := 0
	if err := cmd.Wait(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	p.log(ctx, "shell", "closed", fmt.Sprintf("exit %d", code))
	if err := stream.Send(&pb.ShellOut{Exited: true, ExitCode: int32(code)}); err != nil && !errors.Is(err, io.EOF) {
		return nil
	}
	return nil
}
