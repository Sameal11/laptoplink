// Package clipboard reads and writes the Wayland clipboard with wl-clipboard.
package clipboard

import (
	"context"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/execx"
)

const maxBytes = 1 << 20

type Plugin struct {
	pb.UnimplementedClipboardServer
	Run   execx.Func
	Quiet func(ctx context.Context, stdin, name string, args ...string) error
}

func New() *Plugin { return &Plugin{Run: execx.Run, Quiet: execx.Quiet} }

func (p *Plugin) Name() string                     { return "clipboard" }
func (p *Plugin) Permission() string               { return "clipboard" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterClipboardServer(s, p) }

func (p *Plugin) Get(ctx context.Context, _ *pb.Empty) (*pb.ClipboardContent, error) {
	out, err := p.Run(ctx, "", "wl-paste", "--no-newline", "--type", "text")
	if err != nil {
		return &pb.ClipboardContent{}, nil // empty or non-text clipboard
	}
	if len(out) > maxBytes {
		out = out[:maxBytes]
	}
	if !utf8.Valid(out) {
		return &pb.ClipboardContent{}, nil
	}
	return &pb.ClipboardContent{Text: string(out)}, nil
}

func (p *Plugin) Set(ctx context.Context, c *pb.ClipboardContent) (*pb.Ack, error) {
	if len(c.GetText()) > maxBytes {
		return nil, status.Error(codes.InvalidArgument, "clipboard text too large")
	}
	if err := p.Quiet(ctx, c.GetText(), "wl-copy"); err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "wl-copy: %v", err)
	}
	return &pb.Ack{Ok: true}, nil
}
