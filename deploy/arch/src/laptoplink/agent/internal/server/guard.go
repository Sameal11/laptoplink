package server

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authctx"
	"github.com/Sameal11/laptoplink/agent/internal/authn"
	"github.com/Sameal11/laptoplink/agent/internal/ca"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

const (
	mdNonce = "x-approval-nonce"
	mdSig   = "x-approval-sig"
)

// Guard is the single place where authentication and permission checks happen.
type Guard struct {
	reg      *registry.Registry
	store    *authn.Store
	audit    audit.Logger
	sessions *Sessions
	services map[string]string // plugin service -> permission

	mu       sync.Mutex
	lastSeen map[string]time.Time
}

func newGuard(reg *registry.Registry, store *authn.Store, al audit.Logger, s *Sessions, services map[string]string) *Guard {
	return &Guard{reg: reg, store: store, audit: al, sessions: s, services: services, lastSeen: map[string]time.Time{}}
}

func (g *Guard) deny(code codes.Code, devID, method, msg string) error {
	g.audit.Log(audit.Event{Kind: audit.Denied, DeviceID: devID, Action: method, Result: msg})
	return status.Error(code, msg)
}

func clientSerial(ctx context.Context) (string, bool) {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return "", false
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(ti.State.VerifiedChains) == 0 || len(ti.State.VerifiedChains[0]) == 0 {
		return "", false
	}
	return ca.SerialHex(ti.State.VerifiedChains[0][0].SerialNumber), true
}

// authorize runs the interceptor steps in the order the guide specifies.
func (g *Guard) authorize(ctx context.Context, method string) (context.Context, error) {
	pol, ok := lookupPolicy(method, g.services)
	if !ok {
		return ctx, g.deny(codes.Unimplemented, "", method, "unknown method")
	}
	if pol.Public {
		return ctx, nil
	}
	serial, ok := clientSerial(ctx)
	if !ok {
		return ctx, g.deny(codes.Unauthenticated, "", method, "client certificate required")
	}
	dev, err := g.reg.GetBySerial(serial)
	if err != nil {
		return ctx, g.deny(codes.Unauthenticated, "", method, "unknown device")
	}
	if dev.Revoked() {
		return ctx, g.deny(codes.Unauthenticated, dev.ID, method, "device revoked")
	}
	if pol.Perm != "" && !dev.Has(pol.Perm) {
		return ctx, g.deny(codes.PermissionDenied, dev.ID, method, "missing permission "+pol.Perm)
	}
	g.touch(dev)
	md, _ := metadata.FromIncomingContext(ctx)
	ap := &approver{g: g, dev: dev, md: md}
	ctx = authctx.With(ctx, dev, ap, method)
	if pol.Approval {
		if err := ap.Require(method); err != nil {
			return ctx, err
		}
	}
	return ctx, nil
}

func (g *Guard) touch(dev registry.Device) {
	g.mu.Lock()
	last, seen := g.lastSeen[dev.ID]
	now := time.Now()
	if !seen || now.Sub(last) > 30*time.Second {
		g.lastSeen[dev.ID] = now
		g.mu.Unlock()
		g.reg.Touch(dev.ID)
		if !seen || now.Sub(last) > 5*time.Minute {
			g.audit.Log(audit.Event{Kind: audit.Connect, DeviceID: dev.ID, Action: "connect", Result: "ok", Detail: dev.Name})
		}
		return
	}
	g.mu.Unlock()
}

type approver struct {
	g   *Guard
	dev registry.Device
	md  metadata.MD
}

// Require verifies the fingerprint proof carried in call metadata for method.
func (a *approver) Require(method string) error {
	n, s := a.md.Get(mdNonce), a.md.Get(mdSig)
	if len(n) == 0 || len(s) == 0 {
		return a.fail("approval required: fingerprint proof missing", method)
	}
	nonce, err1 := base64.StdEncoding.DecodeString(n[0])
	sig, err2 := base64.StdEncoding.DecodeString(s[0])
	if err1 != nil || err2 != nil {
		return a.fail("approval required: malformed proof", method)
	}
	if err := a.g.store.Check(nonce, sig, a.dev.ApprovalPubKey, "approve:"+method, a.dev.ID); err != nil {
		return a.fail("approval required: "+err.Error(), method)
	}
	a.g.audit.Log(audit.Event{Kind: audit.Approve, DeviceID: a.dev.ID, Action: method, Result: "ok"})
	return nil
}

func (a *approver) fail(msg, method string) error {
	return a.g.deny(codes.PermissionDenied, a.dev.ID, method, msg)
}

func (g *Guard) Unary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		ctx, err := g.authorize(ctx, info.FullMethod)
		if err != nil {
			return nil, err
		}
		return h(ctx, req)
	}
}

type wrapped struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrapped) Context() context.Context { return w.ctx }

func (g *Guard) Stream() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) error {
		ctx, err := g.authorize(ss.Context(), info.FullMethod)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		if dev, ok := authctx.Device(ctx); ok {
			remove := g.sessions.Add(dev.ID, cancel)
			defer remove()
		}
		herr := h(srv, &wrapped{ServerStream: ss, ctx: ctx})
		if context.Cause(ctx) == errKicked {
			return status.Error(codes.Unauthenticated, "device revoked")
		}
		return herr
	}
}

func tlsConfig(cert tls.Certificate, c *ca.CA) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    c.Pool(),
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"h2"},
	}
}
