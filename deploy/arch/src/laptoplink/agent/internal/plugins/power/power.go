// Package power locks, suspends and powers off the laptop.
package power

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Sameal11/laptoplink/agent/internal/plugins/execx"
)

type Controller struct{ Run execx.Func }

func New() *Controller { return &Controller{Run: execx.Run} }

func (c *Controller) do(ctx context.Context, name string, args ...string) error {
	if out, err := c.Run(ctx, "", name, args...); err != nil {
		return fmt.Errorf("%s %v: %w: %s", name, args, err, out)
	}
	return nil
}

func (c *Controller) Lock(ctx context.Context) error { return c.do(ctx, "loginctl", "lock-session") }
func (c *Controller) Unlock(ctx context.Context) error {
	return c.do(ctx, "loginctl", "unlock-session")
}

// Locked reports whether the screen is locked. If it cannot tell, it says true (fail closed).
func (c *Controller) Locked(ctx context.Context) bool {
	id := os.Getenv("XDG_SESSION_ID")
	if id == "" {
		id = "auto"
	}
	out, err := c.Run(ctx, "", "loginctl", "show-session", id, "-p", "LockedHint", "--value")
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(out)) != "no"
}
func (c *Controller) Suspend(ctx context.Context) error  { return c.do(ctx, "systemctl", "suspend") }
func (c *Controller) Poweroff(ctx context.Context) error { return c.do(ctx, "systemctl", "poweroff") }
