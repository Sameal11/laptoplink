// Package pairing issues one-time pairing tokens and enrols new devices.
package pairing

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authn"
	"github.com/Sameal11/laptoplink/agent/internal/ca"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/registry"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
)

const (
	TokenTTL    = 2 * time.Minute
	maxFailures = 5
	failWindow  = time.Minute
)

type token struct {
	name    string
	perms   []string
	expires time.Time
}

type Manager struct {
	mu       sync.Mutex
	tokens   map[[32]byte]*token
	failures []time.Time
	now      func() time.Time

	ca           *ca.CA
	reg          *registry.Registry
	audit        audit.Logger
	host         string
	port         int
	defaultPerms []string
}

func New(c *ca.CA, reg *registry.Registry, al audit.Logger, host string, port int, defaultPerms []string) *Manager {
	return &Manager{tokens: map[[32]byte]*token{}, now: time.Now, ca: c, reg: reg, audit: al, host: host, port: port, defaultPerms: defaultPerms}
}

func (m *Manager) SetClock(f func() time.Time) { m.mu.Lock(); m.now = f; m.mu.Unlock() }

// NewToken creates a single-use token. Empty perms means the configured defaults.
func (m *Manager) NewToken(name string, perms []string) (string, time.Time, []string, error) {
	if len(perms) == 0 {
		perms = m.defaultPerms
	}
	if err := config.ValidatePermissions(perms); err != nil {
		return "", time.Time{}, nil, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, nil, err
	}
	tok := base64.RawURLEncoding.EncodeToString(raw)
	m.mu.Lock()
	defer m.mu.Unlock()
	exp := m.now().Add(TokenTTL)
	m.tokens[sha256.Sum256([]byte(tok))] = &token{name: name, perms: append([]string(nil), perms...), expires: exp}
	return tok, exp, perms, nil
}

// Payload is the text encoded in the QR code.
func (m *Manager) Payload(tok string) string {
	q := url.Values{}
	q.Set("v", "1")
	q.Set("host", m.host)
	q.Set("port", strconv.Itoa(m.port))
	q.Set("ca", m.ca.Fingerprint())
	q.Set("token", tok)
	return "laptoplink://pair?" + q.Encode()
}

// Redeem validates the token and enrols the device.
func (m *Manager) Redeem(req *pb.PairRequest) (*pb.PairResponse, error) {
	t, err := m.take(req.GetToken())
	if err != nil {
		m.audit.Log(audit.Event{Kind: audit.Denied, Action: "pair", Result: "bad token"})
		return nil, err
	}
	if err := authn.ParsePublicKey(req.GetApprovalPubkeyDer()); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "approval key: %v", err)
	}
	id, err := newUUID()
	if err != nil {
		return nil, status.Error(codes.Internal, "uuid")
	}
	certDER, serial, err := m.ca.IssueClient(req.GetCsrDer(), id)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}
	name := req.GetDeviceName()
	if name == "" {
		name = t.name
	}
	if len(name) > 64 {
		name = name[:64]
	}
	dev := registry.Device{ID: id, Name: name, CertSerial: serial, ApprovalPubKey: req.GetApprovalPubkeyDer(), Permissions: t.perms, CreatedAt: m.now()}
	if err := m.reg.Add(dev); err != nil {
		return nil, status.Error(codes.Internal, "registry")
	}
	m.audit.Log(audit.Event{Kind: audit.Pair, DeviceID: id, Action: "pair", Result: "ok", Detail: name})
	return &pb.PairResponse{DeviceId: id, ClientCertDer: certDER, CaCertDer: m.ca.CertDER(), Permissions: t.perms}, nil
}

// take finds and destroys a token; repeated failures invalidate all tokens.
func (m *Manager) take(tok string) (*token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for k, t := range m.tokens {
		if now.After(t.expires) {
			delete(m.tokens, k)
		}
	}
	var keep []time.Time
	for _, f := range m.failures {
		if now.Sub(f) < failWindow {
			keep = append(keep, f)
		}
	}
	m.failures = keep
	key := sha256.Sum256([]byte(tok))
	t, ok := m.tokens[key]
	if !ok {
		m.failures = append(m.failures, now)
		if len(m.failures) >= maxFailures {
			m.tokens = map[[32]byte]*token{}
		}
		return nil, status.Error(codes.PermissionDenied, "invalid or expired pairing token")
	}
	delete(m.tokens, key)
	return t, nil
}

func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:]), nil
}
