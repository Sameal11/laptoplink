package commands

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

type denyApprover struct{}

func (denyApprover) Require(string) error {
	return status.Error(codes.PermissionDenied, "approval required")
}

func TestRun(t *testing.T) {
	mem := &audit.Memory{}
	p := New([]config.CommandConfig{
		{Name: "safe", Exec: []string{"echo", "hi"}, Safe: true},
		{Name: "risky", Exec: []string{"echo", "x"}},
	}, mem)
	var got []string
	p.Exec = func(ctx context.Context, d time.Duration, argv []string) ([]byte, int, error) {
		got = argv
		return []byte("out"), 0, nil
	}
	ctx := authctx.With(context.Background(), registry.Device{ID: "d1"}, denyApprover{}, "/m")
	r, err := p.Run(ctx, &pb.RunRequest{Name: "safe"})
	if err != nil || r.Output != "out" || got[0] != "echo" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := p.Run(ctx, &pb.RunRequest{Name: "risky"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("risky without approval: %v", err)
	}
	if _, err := p.Run(ctx, &pb.RunRequest{Name: "rm -rf /"}); status.Code(err) != codes.NotFound {
		t.Fatalf("free-form name: %v", err)
	}
	if l, _ := p.List(ctx, &pb.Empty{}); len(l.Commands) != 2 {
		t.Fatal("list")
	}
	if len(mem.Events) != 1 {
		t.Fatalf("audit: %+v", mem.Events)
	}
}
