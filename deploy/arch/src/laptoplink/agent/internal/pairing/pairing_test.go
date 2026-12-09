package pairing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"net/url"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/ca"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

func setup(t *testing.T) (*Manager, *ca.CA, *time.Time) {
	c, err := ca.LoadOrCreate(t.TempDir(), "h")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	m := New(c, reg, &audit.Memory{}, "arch-laptop", 7443, []string{"ping"})
	now := time.Now()
	m.SetClock(func() time.Time { return now })
	return m, c, &now
}

func req(tok string) *pb.PairRequest {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	a, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csr, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, k)
	pub, _ := x509.MarshalPKIXPublicKey(&a.PublicKey)
	return &pb.PairRequest{Token: tok, CsrDer: csr, ApprovalPubkeyDer: pub, DeviceName: "p"}
}

func TestTokenSingleUse(t *testing.T) {
	m, _, _ := setup(t)
	tok, _, _, _ := m.NewToken("p", nil)
	if _, err := m.Redeem(req(tok)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Redeem(req(tok)); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("reuse: %v", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	m, _, now := setup(t)
	tok, _, _, _ := m.NewToken("p", nil)
	*now = now.Add(TokenTTL + time.Second)
	if _, err := m.Redeem(req(tok)); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestLockoutAfterFailures(t *testing.T) {
	m, _, _ := setup(t)
	good, _, _, _ := m.NewToken("p", nil)
	for i := 0; i < maxFailures; i++ {
		m.Redeem(req("guess"))
	}
	if _, err := m.Redeem(req(good)); err == nil {
		t.Fatal("outstanding token survived brute force")
	}
}

func TestPayloadAndPermissions(t *testing.T) {
	m, c, _ := setup(t)
	if _, _, _, err := m.NewToken("p", []string{"launch-missiles"}); err == nil {
		t.Fatal("unknown permission accepted")
	}
	u, err := url.Parse(m.Payload("TOKEN"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "laptoplink" || u.Host != "pair" || q.Get("v") != "1" || q.Get("host") != "arch-laptop" || q.Get("port") != "7443" || q.Get("ca") != c.Fingerprint() || q.Get("token") != "TOKEN" {
		t.Fatalf("%s", u)
	}
	if len(c.Fingerprint()) != 64 {
		t.Fatal("fingerprint length")
	}
}

func TestRejectsBadCSRAndKey(t *testing.T) {
	m, _, _ := setup(t)
	tok, _, _, _ := m.NewToken("p", nil)
	r := req(tok)
	r.CsrDer = []byte("junk")
	if _, err := m.Redeem(r); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("junk csr: %v", err)
	}
}
