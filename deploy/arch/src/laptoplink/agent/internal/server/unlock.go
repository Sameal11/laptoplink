package server

import (
	"bytes"
	"context"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authn"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

const settingUnlock = "unlock_enabled"

// Result is what the PAM module is told.
type Result struct {
	Status string // OK, DENY, UNAVAILABLE
	Reason string
}

type subscriber struct {
	deviceID string
	ch       chan *pb.ChallengeEvent
}

type pendingUnlock struct {
	ch   authn.Challenge
	done chan Result
}

// Unlocker brokers unlock requests between the PAM module and subscribed phones.
type Unlocker struct {
	mu         sync.Mutex
	subs       map[*subscriber]struct{}
	cur        *pendingUnlock
	store      *authn.Store
	reg        *registry.Registry
	audit      audit.Logger
	hostname   string
	cfgEnabled bool
}

func NewUnlocker(store *authn.Store, reg *registry.Registry, al audit.Logger, hostname string, cfgEnabled bool) *Unlocker {
	return &Unlocker{subs: map[*subscriber]struct{}{}, store: store, reg: reg, audit: al, hostname: hostname, cfgEnabled: cfgEnabled}
}

func (u *Unlocker) Enabled() bool {
	if v, ok := u.reg.Setting(settingUnlock); ok {
		return v == "1"
	}
	return u.cfgEnabled
}

func (u *Unlocker) SetEnabled(on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	return u.reg.SetSetting(settingUnlock, v)
}

func (u *Unlocker) Subscribers() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.subs)
}

func (u *Unlocker) event(c authn.Challenge) *pb.ChallengeEvent {
	return &pb.ChallengeEvent{Nonce: c.Nonce, ExpiresUnix: c.Expires.Unix(), SessionId: c.SessionID, Hostname: u.hostname}
}

// Subscribe registers a phone. A challenge that is already pending is delivered at once.
func (u *Unlocker) Subscribe(deviceID string) (<-chan *pb.ChallengeEvent, func()) {
	s := &subscriber{deviceID: deviceID, ch: make(chan *pb.ChallengeEvent, 4)}
	u.mu.Lock()
	u.subs[s] = struct{}{}
	if u.cur != nil && time.Now().Before(u.cur.ch.Expires) {
		s.ch <- u.event(u.cur.ch)
	}
	u.mu.Unlock()
	return s.ch, func() { u.mu.Lock(); delete(u.subs, s); u.mu.Unlock() }
}

// Request asks every subscribed phone to approve an unlock and waits for the answer.
func (u *Unlocker) Request(ctx context.Context, timeout time.Duration) Result {
	if !u.Enabled() {
		return Result{"UNAVAILABLE", "unlock disabled"}
	}
	if timeout > authn.NonceTTL {
		timeout = authn.NonceTTL
	}
	u.mu.Lock()
	if len(u.subs) == 0 {
		u.mu.Unlock()
		return Result{"UNAVAILABLE", "no phone connected"}
	}
	if u.cur != nil {
		u.cur.done <- Result{"UNAVAILABLE", "superseded"}
	}
	p := &pendingUnlock{ch: u.store.New("unlock", ""), done: make(chan Result, 1)}
	u.cur = p
	ev := u.event(p.ch)
	for s := range u.subs {
		select {
		case s.ch <- ev:
		default:
		}
	}
	u.mu.Unlock()
	u.audit.Log(audit.Event{Kind: audit.Unlock, Action: "request", Result: "sent"})

	t := time.NewTimer(timeout)
	defer t.Stop()
	var res Result
	select {
	case res = <-p.done:
	case <-t.C:
		res = Result{"UNAVAILABLE", "timeout"}
	case <-ctx.Done():
		res = Result{"UNAVAILABLE", "cancelled"}
	}
	u.mu.Lock()
	if u.cur == p {
		u.cur = nil
	}
	u.mu.Unlock()
	if res.Status != "OK" {
		u.audit.Log(audit.Event{Kind: audit.Unlock, Action: "request", Result: res.Status, Detail: res.Reason})
	}
	return res
}

// Respond handles a phone's answer to the pending challenge.
func (u *Unlocker) Respond(dev registry.Device, nonce, sig []byte, denied bool) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	p := u.cur
	if p == nil || !bytes.Equal(p.ch.Nonce, nonce) {
		return status.Error(codes.FailedPrecondition, "no pending unlock for that nonce")
	}
	if denied {
		u.audit.Log(audit.Event{Kind: audit.Unlock, DeviceID: dev.ID, Action: "respond", Result: "denied"})
		p.done <- Result{"DENY", "denied on phone"}
		u.cur = nil
		return nil
	}
	if err := u.store.Check(nonce, sig, dev.ApprovalPubKey, "unlock", dev.ID); err != nil {
		u.audit.Log(audit.Event{Kind: audit.Denied, DeviceID: dev.ID, Action: "unlock", Result: err.Error()})
		return status.Errorf(codes.PermissionDenied, "invalid proof: %v", err)
	}
	u.audit.Log(audit.Event{Kind: audit.Unlock, DeviceID: dev.ID, Action: "respond", Result: "approved"})
	p.done <- Result{"OK", ""}
	u.cur = nil
	return nil
}
