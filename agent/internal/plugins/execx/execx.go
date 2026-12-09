// Package execx runs external helpers (loginctl, playerctl, wl-copy ...) with timeouts.
package execx

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Func runs a program with optional stdin and returns combined output.
type Func func(ctx context.Context, stdin string, name string, args ...string) ([]byte, error)

const DefaultTimeout = 10 * time.Second

func env() []string {
	e := os.Environ()
	have := false
	for _, kv := range e {
		if strings.HasPrefix(kv, "WAYLAND_DISPLAY=") {
			have = true
		}
	}
	if !have && os.Getenv("XDG_RUNTIME_DIR") != "" {
		e = append(e, "WAYLAND_DISPLAY=wayland-0")
	}
	return e
}

// Run is the real implementation of Func. It never goes through a shell.
func Run(ctx context.Context, stdin string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env()
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.Bytes(), err
}

// RunWithTimeout is like Run with a custom timeout and an output cap.
func RunWithTimeout(ctx context.Context, timeout time.Duration, maxOut int, name string, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env()
	out := &capped{max: maxOut}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return out.buf.Bytes(), code, err
}

// Quiet runs a program whose output is discarded (wl-copy forks and keeps pipes open).
func Quiet(ctx context.Context, stdin string, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env()
	cmd.Stdin = strings.NewReader(stdin)
	return cmd.Run()
}

type capped struct {
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}
