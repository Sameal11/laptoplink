// Package authctx carries the authenticated device through a request context.
package authctx

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

type ctxKey int

const (
	deviceKey ctxKey = iota
	approverKey
	methodKey
)

// Approver verifies a fingerprint-signed approval for the current call.
type Approver interface{ Require(method string) error }

func With(ctx context.Context, d registry.Device, a Approver, method string) context.Context {
	ctx = context.WithValue(ctx, deviceKey, d)
	ctx = context.WithValue(ctx, approverKey, a)
	return context.WithValue(ctx, methodKey, method)
}

func Device(ctx context.Context) (registry.Device, bool) {
	d, ok := ctx.Value(deviceKey).(registry.Device)
	return d, ok
}

func Method(ctx context.Context) string { m, _ := ctx.Value(methodKey).(string); return m }

// RequireApproval makes the current call need a fresh fingerprint proof. Handlers call
// it when only part of a method is sensitive (for example a sensitive file root).
func RequireApproval(ctx context.Context) error {
	a, ok := ctx.Value(approverKey).(Approver)
	if !ok || a == nil {
		return status.Error(codes.Unauthenticated, "no authenticated device")
	}
	return a.Require(Method(ctx))
}
