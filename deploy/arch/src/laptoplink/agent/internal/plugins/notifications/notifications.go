// Package notifications mirrors desktop notifications by watching the session D-Bus.
package notifications

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
)

// Parse reads dbus-monitor output and calls emit for every Notify call.
func Parse(r io.Reader, emit func(*pb.NotificationEvent)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var strs []string
	collecting := false
	var partial *strings.Builder
	for sc.Scan() {
		line := sc.Text()
		if partial != nil { // continuation of a multi-line string
			if strings.HasSuffix(line, "\"") {
				partial.WriteString("\n" + line[:len(line)-1])
				strs = append(strs, partial.String())
				partial = nil
				if len(strs) == 4 {
					emit(event(strs))
					collecting = false
				}
			} else {
				partial.WriteString("\n" + line)
			}
			continue
		}
		if strings.HasPrefix(line, "method call") || strings.HasPrefix(line, "signal ") || strings.HasPrefix(line, "method return") {
			collecting = strings.HasPrefix(line, "method call") && strings.Contains(line, "member=Notify")
			strs = strs[:0]
			continue
		}
		if !collecting {
			continue
		}
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "string \"") {
			continue
		}
		v := t[len("string \""):]
		if strings.HasSuffix(v, "\"") {
			strs = append(strs, v[:len(v)-1])
			if len(strs) == 4 {
				emit(event(strs))
				collecting = false
			}
		} else {
			partial = &strings.Builder{}
			partial.WriteString(v)
		}
	}
	return sc.Err()
}

func event(s []string) *pb.NotificationEvent {
	return &pb.NotificationEvent{App: s[0], Summary: s[2], Body: s[3], UnixTime: time.Now().Unix()}
}

type Plugin struct {
	pb.UnimplementedNotificationsServer
	mu     sync.Mutex
	subs   map[chan *pb.NotificationEvent]struct{}
	cancel context.CancelFunc
	// Start launches the monitor and returns its output; replaceable in tests.
	Start func(ctx context.Context) (io.ReadCloser, error)
}

func New() *Plugin {
	return &Plugin{subs: map[chan *pb.NotificationEvent]struct{}{}, Start: startMonitor}
}

func startMonitor(ctx context.Context) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, "dbus-monitor", "--session",
		"type='method_call',interface='org.freedesktop.Notifications',member='Notify'")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go cmd.Wait()
	return out, nil
}

func (p *Plugin) Name() string                     { return "notifications" }
func (p *Plugin) Permission() string               { return "notifications" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterNotificationsServer(s, p) }

func (p *Plugin) broadcast(e *pb.NotificationEvent) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for ch := range p.subs {
		select {
		case ch <- e:
		default: // slow phone: drop
		}
	}
}

// ensure starts the monitor when the first subscriber arrives.
func (p *Plugin) ensure() error {
	if p.cancel != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	rc, err := p.Start(ctx)
	if err != nil {
		cancel()
		return err
	}
	p.cancel = cancel
	go func() {
		Parse(rc, p.broadcast)
		rc.Close()
		p.mu.Lock()
		p.cancel = nil
		p.mu.Unlock()
	}()
	return nil
}

func (p *Plugin) Subscribe(_ *pb.Empty, stream grpc.ServerStreamingServer[pb.NotificationEvent]) error {
	ch := make(chan *pb.NotificationEvent, 16)
	p.mu.Lock()
	if err := p.ensure(); err != nil {
		p.mu.Unlock()
		return status.Errorf(codes.Unavailable, "dbus-monitor: %v", err)
	}
	p.subs[ch] = struct{}{}
	p.mu.Unlock()
	defer func() { p.mu.Lock(); delete(p.subs, ch); p.mu.Unlock() }()
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case e := <-ch:
			if err := stream.Send(e); err != nil {
				return err
			}
		}
	}
}
