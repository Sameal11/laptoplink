// Package commands runs only the scripts listed in the config file.
package commands

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/execx"
)

const maxOutput = 64 << 10

type Plugin struct {
	pb.UnimplementedCommandsServer
	cmds  map[string]config.CommandConfig
	order []string
	Audit audit.Logger
	// Exec runs argv with a timeout; replaceable in tests.
	Exec func(ctx context.Context, timeout time.Duration, argv []string) ([]byte, int, error)
}

func New(cmds []config.CommandConfig, al audit.Logger) *Plugin {
	p := &Plugin{cmds: map[string]config.CommandConfig{}, Audit: al}
	for _, c := range cmds {
		p.cmds[c.Name] = c
		p.order = append(p.order, c.Name)
	}
	p.Exec = func(ctx context.Context, t time.Duration, argv []string) ([]byte, int, error) {
		return execx.RunWithTimeout(ctx, t, maxOutput, argv[0], argv[1:]...)
	}
	return p
}

func (p *Plugin) Name() string                     { return "commands" }
func (p *Plugin) Permission() string               { return "commands" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterCommandsServer(s, p) }

func (p *Plugin) List(context.Context, *pb.Empty) (*pb.CommandList, error) {
	out := &pb.CommandList{}
	for _, n := range p.order {
		c := p.cmds[n]
		out.Commands = append(out.Commands, &pb.CommandInfo{Name: c.Name, Description: c.Description, Safe: c.Safe})
	}
	return out, nil
}

func (p *Plugin) Run(ctx context.Context, r *pb.RunRequest) (*pb.RunReply, error) {
	c, ok := p.cmds[r.GetName()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "no command named %q", r.GetName())
	}
	if !c.Safe {
		if err := authctx.RequireApproval(ctx); err != nil {
			return nil, err
		}
	}
	timeout := time.Duration(c.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	out, code, err := p.Exec(ctx, timeout, c.Exec)
	dev, _ := authctx.Device(ctx)
	res := "ok"
	if err != nil {
		res = "exit " + itoa(code)
	}
	p.Audit.Log(audit.Event{Kind: audit.Command, DeviceID: dev.ID, Action: c.Name, Result: res})
	return &pb.RunReply{ExitCode: int32(code), Output: string(out)}, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
