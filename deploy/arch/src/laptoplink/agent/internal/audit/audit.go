// Package audit writes structured audit events. Under systemd they land in journald.
package audit

import (
	"context"
	"log/slog"
	"os"
	"sync"
)

const (
	Pair    = "pair"
	Connect = "connect"
	Denied  = "denied"
	Approve = "approve"
	Unlock  = "unlock"
	File    = "file"
	Power   = "power"
	Revoke  = "revoke"
	Command = "command"
	Admin   = "admin"
	Remote  = "remote"
)

type Event struct {
	Kind     string
	DeviceID string
	Action   string
	Result   string
	Detail   string
}

type Logger interface{ Log(Event) }

// Slog logs events through log/slog (key=value text, one line per event).
type Slog struct{ l *slog.Logger }

func NewSlog() *Slog {
	return &Slog{l: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				return slog.Attr{} // journald adds its own timestamp
			}
			return a
		},
	}))}
}

func (s *Slog) Log(e Event) {
	level := slog.LevelInfo
	if e.Kind == Denied {
		level = slog.LevelWarn
	}
	s.l.Log(context.Background(), level, "audit", "event", e.Kind, "device", e.DeviceID, "action", e.Action, "result", e.Result, "detail", e.Detail)
}

// Memory collects events; used by tests.
type Memory struct {
	mu     sync.Mutex
	Events []Event
}

func (m *Memory) Log(e Event) { m.mu.Lock(); m.Events = append(m.Events, e); m.mu.Unlock() }

func (m *Memory) Kinds() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.Events))
	for i, e := range m.Events {
		out[i] = e.Kind
	}
	return out
}

// Nop discards events.
type Nop struct{}

func (Nop) Log(Event) {}
