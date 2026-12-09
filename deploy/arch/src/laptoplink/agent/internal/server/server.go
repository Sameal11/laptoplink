// Package server wires the gRPC server: mTLS, the guard interceptors and all services.
package server

import (
	"crypto/tls"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authn"
	"github.com/Sameal11/laptoplink/agent/internal/ca"
	"github.com/Sameal11/laptoplink/agent/internal/pairing"
	"github.com/Sameal11/laptoplink/agent/internal/plugins"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/power"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

type Options struct {
	Registry   *registry.Registry
	CA         *ca.CA
	Cert       tls.Certificate
	Pairing    *pairing.Manager
	Audit      audit.Logger
	Hostname   string
	Version    string
	Plugins    []plugins.Plugin
	Power      *power.Controller
	StatusRoot string // "" for the real /proc and /sys
	UnlockOn   bool   // config default for unlock
}

type Server struct {
	grpc     *grpc.Server
	Sessions *Sessions
	Unlocker *Unlocker
	Store    *authn.Store
}

func New(o Options) *Server {
	sessions := NewSessions()
	store := authn.NewStore()
	unlocker := NewUnlocker(store, o.Registry, o.Audit, o.Hostname, o.UnlockOn)

	services := map[string]string{} // filled after plugins register; shared with the guard

	guard := newGuard(o.Registry, store, o.Audit, sessions, services)
	srv := grpc.NewServer(
		grpc.Creds(credentials.NewTLS(tlsConfig(o.Cert, o.CA))),
		grpc.UnaryInterceptor(guard.Unary()),
		grpc.StreamInterceptor(guard.Stream()),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 10 * time.Second, PermitWithoutStream: true}),
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}),
	)

	pb.RegisterPairingServer(srv, &pairingService{mgr: o.Pairing, reg: o.Registry, sessions: sessions, audit: o.Audit})
	pb.RegisterAuthServer(srv, &authService{unlocker: unlocker, store: store, services: services})
	pw := o.Power
	if pw == nil {
		pw = power.New()
	}
	pb.RegisterSystemServer(srv, &systemService{hostname: o.Hostname, version: o.Version, power: pw, statusRoot: o.StatusRoot, audit: o.Audit})

	rec := plugins.NewRecorder(srv)
	for _, p := range o.Plugins {
		rec.Add(p)
	}
	for k, v := range rec.Services { // guard and auth service share this map
		services[k] = v
	}
	return &Server{grpc: srv, Sessions: sessions, Unlocker: unlocker, Store: store}
}

func (s *Server) Serve(l net.Listener) error { return s.grpc.Serve(l) }
func (s *Server) Stop()                      { s.grpc.Stop() }
func (s *Server) GracefulStop()              { s.grpc.GracefulStop() }

// GracefulStopTimeout stops gracefully, then forces a stop after d (streams never end on their own).
func (s *Server) GracefulStopTimeout(d time.Duration) {
	done := make(chan struct{})
	go func() { s.grpc.GracefulStop(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		s.grpc.Stop()
	}
}
