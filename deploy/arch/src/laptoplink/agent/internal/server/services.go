package server

import (
	"context"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
	"github.com/Sameal11/laptoplink/agent/internal/authn"
	"github.com/Sameal11/laptoplink/agent/internal/pairing"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/power"
	statuspkg "github.com/Sameal11/laptoplink/agent/internal/plugins/status"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

// ---- Pairing ----

type pairingService struct {
	pb.UnimplementedPairingServer
	mgr      *pairing.Manager
	reg      *registry.Registry
	sessions *Sessions
	audit    audit.Logger
}

func (s *pairingService) Pair(_ context.Context, r *pb.PairRequest) (*pb.PairResponse, error) {
	return s.mgr.Redeem(r)
}

func (s *pairingService) Revoke(ctx context.Context, _ *pb.Empty) (*pb.Ack, error) {
	dev, _ := authctx.Device(ctx)
	if err := s.reg.Revoke(dev.ID); err != nil {
		return nil, status.Error(codes.Internal, "registry")
	}
	s.audit.Log(audit.Event{Kind: audit.Revoke, DeviceID: dev.ID, Action: "self", Result: "ok"})
	go func() { time.Sleep(200 * time.Millisecond); s.sessions.Kick(dev.ID) }() // let the reply go out first
	return &pb.Ack{Ok: true}, nil
}

// ---- Auth ----

type authService struct {
	pb.UnimplementedAuthServer
	unlocker *Unlocker
	store    *authn.Store
	services map[string]string
}

func (s *authService) Subscribe(_ *pb.Empty, stream grpc.ServerStreamingServer[pb.ChallengeEvent]) error {
	ctx := stream.Context()
	dev, _ := authctx.Device(ctx)
	ch, cancel := s.unlocker.Subscribe(dev.ID)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-ch:
			if err := stream.Send(ev); err != nil {
				return err
			}
		}
	}
}

func (s *authService) Respond(ctx context.Context, r *pb.ChallengeResponse) (*pb.Ack, error) {
	dev, _ := authctx.Device(ctx)
	if err := s.unlocker.Respond(dev, r.GetNonce(), r.GetSignatureDer(), r.GetDenied()); err != nil {
		return nil, err
	}
	return &pb.Ack{Ok: true}, nil
}

func (s *authService) BeginApproval(ctx context.Context, r *pb.ApprovalRequest) (*pb.ApprovalChallenge, error) {
	pol, ok := lookupPolicy(r.GetMethod(), s.services)
	if !ok || pol.Public {
		return nil, status.Error(codes.InvalidArgument, "unknown method")
	}
	dev, _ := authctx.Device(ctx)
	c := s.store.New("approve:"+r.GetMethod(), dev.ID)
	return &pb.ApprovalChallenge{Nonce: c.Nonce, ExpiresUnix: c.Expires.Unix(), SessionId: c.SessionID, Method: r.GetMethod()}, nil
}

// ---- System ----

type systemService struct {
	pb.UnimplementedSystemServer
	hostname   string
	version    string
	power      *power.Controller
	statusRoot string
	audit      audit.Logger
}

func (s *systemService) Ping(context.Context, *pb.Empty) (*pb.PingReply, error) {
	h := s.hostname
	if h == "" {
		h, _ = os.Hostname()
	}
	return &pb.PingReply{Hostname: h, Version: s.version, UnixTime: time.Now().Unix()}, nil
}

func (s *systemService) Status(context.Context, *pb.Empty) (*pb.StatusReply, error) {
	return statuspkg.Read(s.statusRoot), nil
}

func (s *systemService) act(ctx context.Context, name string, f func(context.Context) error) (*pb.Ack, error) {
	dev, _ := authctx.Device(ctx)
	if err := f(context.WithoutCancel(ctx)); err != nil {
		s.audit.Log(audit.Event{Kind: audit.Power, DeviceID: dev.ID, Action: name, Result: "error", Detail: err.Error()})
		return nil, status.Errorf(codes.Internal, "%s failed", name)
	}
	s.audit.Log(audit.Event{Kind: audit.Power, DeviceID: dev.ID, Action: name, Result: "ok"})
	return &pb.Ack{Ok: true}, nil
}

func (s *systemService) Lock(ctx context.Context, _ *pb.Empty) (*pb.Ack, error) {
	return s.act(ctx, "lock", s.power.Lock)
}
func (s *systemService) Unlock(ctx context.Context, _ *pb.Empty) (*pb.Ack, error) {
	return s.act(ctx, "unlock", s.power.Unlock)
}
func (s *systemService) Suspend(ctx context.Context, _ *pb.Empty) (*pb.Ack, error) {
	return s.act(ctx, "suspend", s.power.Suspend)
}
func (s *systemService) Poweroff(ctx context.Context, _ *pb.Empty) (*pb.Ack, error) {
	return s.act(ctx, "poweroff", s.power.Poweroff)
}
