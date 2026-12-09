package server_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/inbox"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/remote"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/authn"
	"github.com/Sameal11/laptoplink/agent/internal/ca"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/pairing"
	"github.com/Sameal11/laptoplink/agent/internal/plugins"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/commands"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/files"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/power"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
	"github.com/Sameal11/laptoplink/agent/internal/server"
)

type env struct {
	t       *testing.T
	ca      *ca.CA
	reg     *registry.Registry
	pm      *pairing.Manager
	srv     *server.Server
	addr    string
	audit   *audit.Memory
	powered []string
	mu      sync.Mutex
	share   string
	private string
	locked  atomic.Bool
	inbox   *inbox.Plugin
	files   *files.Plugin
	opened  []string
	vnc     net.Listener
	grdctl  []string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, audit: &audit.Memory{}}
	dir := t.TempDir()
	var err error
	if e.ca, err = ca.LoadOrCreate(filepath.Join(dir, "ca"), "testhost"); err != nil {
		t.Fatal(err)
	}
	if e.reg, err = registry.Open(":memory:"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.reg.Close() })
	cert, err := e.ca.EnsureServerCert([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	e.pm = pairing.New(e.ca, e.reg, e.audit, "localhost", 0, config.DefaultPermissions)

	e.share = filepath.Join(dir, "share")
	e.private = filepath.Join(dir, "private")
	os.MkdirAll(e.share, 0o755)
	os.MkdirAll(e.private, 0o755)
	os.WriteFile(filepath.Join(e.private, "secret.txt"), []byte("s3cret"), 0o644)
	os.WriteFile(filepath.Join(e.share, "hello.txt"), []byte("hello"), 0o644)
	pol := files.NewPolicy(config.FilesConfig{Allow: []string{e.share}, Sensitive: []string{e.private}, MaxFileMB: 1, ReadOnly: true, Approval: "locked", ApprovalMinutes: 10})
	fp := files.New(pol, e.audit)
	e.files = fp
	fp.Locked = func(context.Context) bool { return e.locked.Load() }
	e.inbox = inbox.New(config.InboxConfig{Dir: filepath.Join(dir, "inbox"), OpenLinks: true}, 1, e.audit)
	e.inbox.Open = func(u string) error { e.mu.Lock(); e.opened = append(e.opened, u); e.mu.Unlock(); return nil }
	e.vnc, _ = net.Listen("tcp", "127.0.0.1:0")
	t.Cleanup(func() { e.vnc.Close() })
	go func() { // fake VNC server: greets, then echoes
		for {
			c, err := e.vnc.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); c.Write([]byte("RFB 003.008\n")); io.Copy(c, c) }()
		}
	}()
	pwFile := filepath.Join(dir, "vnc.pass")
	os.WriteFile(pwFile, []byte("secret12\n"), 0o600)
	e.grdctl = nil
	rp := remote.New(config.RemoteConfig{VNCAddr: e.vnc.Addr().String(), Shell: "/bin/sh"}, pwFile, e.audit)
	rp.ManageVNC = true
	rp.Grdctl = func(args ...string) error {
		e.mu.Lock()
		e.grdctl = append(e.grdctl, strings.Join(args, " "))
		e.mu.Unlock()
		return nil
	}
	cmds := commands.New([]config.CommandConfig{{Name: "risky", Exec: []string{"true"}}}, e.audit)
	cmds.Exec = func(context.Context, time.Duration, []string) ([]byte, int, error) { return []byte("ran"), 0, nil }

	pw := &power.Controller{Run: func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		e.mu.Lock()
		e.powered = append(e.powered, name+" "+args[0])
		e.mu.Unlock()
		return nil, nil
	}}
	e.srv = server.New(server.Options{Registry: e.reg, CA: e.ca, Cert: cert, Pairing: e.pm, Audit: e.audit, Hostname: "testhost",
		Version: "test", Power: pw, UnlockOn: true, StatusRoot: dir,
		Plugins: []plugins.Plugin{fp, cmds, e.inbox, rp}})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e.addr = l.Addr().String()
	go e.srv.Serve(l)
	t.Cleanup(e.srv.Stop)
	return e
}

type phone struct {
	e        *env
	transKey *ecdsa.PrivateKey
	apprKey  *ecdsa.PrivateKey
	deviceID string
	certDER  []byte
	conn     *grpc.ClientConn
}

func (e *env) dial(cert *tls.Certificate) *grpc.ClientConn {
	pool := e.ca.Pool()
	cfg := &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS13}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	c, err := grpc.NewClient(e.addr, grpc.WithTransportCredentials(credentials.NewTLS(cfg)))
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.Close() })
	return c
}

func (e *env) newPhone(perms ...string) *phone {
	e.t.Helper()
	p := &phone{e: e}
	p.transKey, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p.apprKey, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tok, _, _, err := e.pm.NewToken("test phone", perms)
	if err != nil {
		e.t.Fatal(err)
	}
	p.pair(tok)
	p.connect()
	return p
}

func (p *phone) pair(tok string) {
	csr, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "phone"}}, p.transKey)
	pub, _ := x509.MarshalPKIXPublicKey(&p.apprKey.PublicKey)
	resp, err := pb.NewPairingClient(p.e.dial(nil)).Pair(context.Background(), &pb.PairRequest{Token: tok, CsrDer: csr, ApprovalPubkeyDer: pub, DeviceName: "Test"})
	if err != nil {
		p.e.t.Fatalf("pair: %v", err)
	}
	p.deviceID, p.certDER = resp.DeviceId, resp.ClientCertDer
}

func (p *phone) connect() {
	p.conn = p.e.dial(&tls.Certificate{Certificate: [][]byte{p.certDER}, PrivateKey: p.transKey})
}

func (p *phone) sign(purpose, session string, nonce []byte) []byte {
	h := sha256.Sum256(authn.Message(purpose, p.deviceID, session, nonce))
	s, _ := ecdsa.SignASN1(rand.Reader, p.apprKey, h[:])
	return s
}

// approve returns a context carrying a fresh fingerprint proof for method.
func (p *phone) approve(method string) context.Context {
	ch, err := pb.NewAuthClient(p.conn).BeginApproval(context.Background(), &pb.ApprovalRequest{Method: method})
	if err != nil {
		p.e.t.Fatalf("BeginApproval: %v", err)
	}
	sig := p.sign("approve:"+method, ch.SessionId, ch.Nonce)
	return metadata.AppendToOutgoingContext(context.Background(),
		"x-approval-nonce", base64.StdEncoding.EncodeToString(ch.Nonce), "x-approval-sig", base64.StdEncoding.EncodeToString(sig))
}

func code(err error) codes.Code { return status.Code(err) }

func TestPairingAndMutualTLS(t *testing.T) {
	e := newEnv(t)
	// no certificate: only Pair is allowed
	if _, err := pb.NewSystemClient(e.dial(nil)).Ping(context.Background(), &pb.Empty{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no cert: %v", err)
	}
	// a bad token is refused
	if _, err := pb.NewPairingClient(e.dial(nil)).Pair(context.Background(), &pb.PairRequest{Token: "nope"}); code(err) != codes.PermissionDenied {
		t.Fatalf("bad token: %v", err)
	}
	p := e.newPhone()
	r, err := pb.NewSystemClient(p.conn).Ping(context.Background(), &pb.Empty{})
	if err != nil || r.Hostname != "testhost" {
		t.Fatalf("ping: %v %+v", err, r)
	}
	if _, err := pb.NewSystemClient(p.conn).Status(context.Background(), &pb.Empty{}); err != nil {
		t.Fatalf("status: %v", err)
	}
	// a token cannot be reused
	tok, _, _, _ := e.pm.NewToken("x", nil)
	p.pair(tok)
	csr, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, p.transKey)
	pub, _ := x509.MarshalPKIXPublicKey(&p.apprKey.PublicKey)
	if _, err := pb.NewPairingClient(e.dial(nil)).Pair(context.Background(), &pb.PairRequest{Token: tok, CsrDer: csr, ApprovalPubkeyDer: pub}); code(err) != codes.PermissionDenied {
		t.Fatalf("token reuse: %v", err)
	}
}

func TestForeignCAClientRefused(t *testing.T) {
	e := newEnv(t)
	other, _ := ca.LoadOrCreate(t.TempDir(), "evil")
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csr, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	der, _, err := other.IssueClient(csr, "evil-device")
	if err != nil {
		t.Fatal(err)
	}
	conn := e.dial(&tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key})
	if _, err := pb.NewSystemClient(conn).Ping(context.Background(), &pb.Empty{}); err == nil {
		t.Fatal("certificate from another CA was accepted")
	}
}

func TestPermissionsAndRevocation(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("ping", "unlock")
	sys := pb.NewSystemClient(p.conn)
	if _, err := sys.Ping(context.Background(), &pb.Empty{}); err != nil {
		t.Fatal(err)
	}
	if _, err := sys.Lock(context.Background(), &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("lock without power perm: %v", err)
	}
	// open stream, then revoke: stream must end and calls must fail at once
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := pb.NewAuthClient(p.conn).Subscribe(ctx, &pb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.srv.Sessions.Connected(p.deviceID) })
	if err := e.reg.Revoke(p.deviceID); err != nil {
		t.Fatal(err)
	}
	e.srv.Sessions.Kick(p.deviceID)
	if _, err := st.Recv(); code(err) != codes.Unauthenticated {
		t.Fatalf("stream after revoke: %v", err)
	}
	if _, err := sys.Ping(context.Background(), &pb.Empty{}); code(err) != codes.Unauthenticated {
		t.Fatalf("call after revoke: %v", err)
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestPoweroffNeedsFreshApproval(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("power")
	sys := pb.NewSystemClient(p.conn)
	const m = "/laptoplink.v1.System/Poweroff"
	if _, err := sys.Poweroff(context.Background(), &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("no approval: %v", err)
	}
	// a proof for another method is useless
	ctxOther := p.approve("/laptoplink.v1.System/Lock")
	if _, err := sys.Poweroff(ctxOther, &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("wrong method proof: %v", err)
	}
	ctx := p.approve(m)
	if _, err := sys.Poweroff(ctx, &pb.Empty{}); err != nil {
		t.Fatalf("with approval: %v", err)
	}
	if len(e.powered) != 1 || e.powered[0] != "systemctl poweroff" {
		t.Fatalf("powered: %v", e.powered)
	}
	// replay of the very same proof
	if _, err := sys.Poweroff(ctx, &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("replay: %v", err)
	}
	// Lock does not need a fingerprint
	if _, err := sys.Lock(context.Background(), &pb.Empty{}); err != nil {
		t.Fatal(err)
	}
	// proof signed by a different device key is refused
	other := e.newPhone("power")
	ch, _ := pb.NewAuthClient(p.conn).BeginApproval(context.Background(), &pb.ApprovalRequest{Method: m})
	forged := other.sign("approve:"+m, ch.SessionId, ch.Nonce)
	fctx := metadata.AppendToOutgoingContext(context.Background(), "x-approval-nonce", base64.StdEncoding.EncodeToString(ch.Nonce), "x-approval-sig", base64.StdEncoding.EncodeToString(forged))
	if _, err := sys.Poweroff(fctx, &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("forged proof: %v", err)
	}
	kinds := e.audit.Kinds()
	for _, want := range []string{audit.Pair, audit.Approve, audit.Denied, audit.Power} {
		found := false
		for _, k := range kinds {
			found = found || k == want
		}
		if !found {
			t.Errorf("audit log has no %q event: %v", want, kinds)
		}
	}
}

func TestUnlockFlow(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("unlock")

	// nobody listening
	if r := e.srv.Unlocker.Request(context.Background(), time.Second); r.Status != "UNAVAILABLE" {
		t.Fatalf("no subscriber: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := pb.NewAuthClient(p.conn).Subscribe(ctx, &pb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.srv.Unlocker.Subscribers() == 1 })

	ask := func() chan server.Result {
		ch := make(chan server.Result, 1)
		go func() { ch <- e.srv.Unlocker.Request(context.Background(), 5*time.Second) }()
		return ch
	}
	// approved
	res := ask()
	ev, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if ev.Hostname != "testhost" || len(ev.Nonce) != 32 {
		t.Fatalf("event %+v", ev)
	}
	badSig := p.sign("unlock", ev.SessionId, append([]byte{}, ev.Nonce[:31]...)) // signature over a different nonce
	if _, err := pb.NewAuthClient(p.conn).Respond(context.Background(), &pb.ChallengeResponse{Nonce: ev.Nonce, SignatureDer: badSig}); code(err) != codes.PermissionDenied {
		t.Fatalf("bad signature: %v", err)
	}
	sig := p.sign("unlock", ev.SessionId, ev.Nonce)
	if _, err := pb.NewAuthClient(p.conn).Respond(context.Background(), &pb.ChallengeResponse{Nonce: ev.Nonce, SignatureDer: sig}); err != nil {
		t.Fatal(err)
	}
	if r := <-res; r.Status != "OK" {
		t.Fatalf("want OK, got %+v", r)
	}
	// replay of the same signature
	if _, err := pb.NewAuthClient(p.conn).Respond(context.Background(), &pb.ChallengeResponse{Nonce: ev.Nonce, SignatureDer: sig}); code(err) != codes.FailedPrecondition {
		t.Fatalf("replay: %v", err)
	}
	// denied on the phone
	res = ask()
	ev, _ = stream.Recv()
	pb.NewAuthClient(p.conn).Respond(context.Background(), &pb.ChallengeResponse{Nonce: ev.Nonce, Denied: true})
	if r := <-res; r.Status != "DENY" {
		t.Fatalf("want DENY, got %+v", r)
	}
	// recovery switch
	e.srv.Unlocker.SetEnabled(false)
	if r := e.srv.Unlocker.Request(context.Background(), time.Second); r.Status != "UNAVAILABLE" || r.Reason != "unlock disabled" {
		t.Fatalf("disabled: %+v", r)
	}
	e.srv.Unlocker.SetEnabled(true)
	// phone ignores the prompt: timeout, not an approval
	if r := e.srv.Unlocker.Request(context.Background(), 300*time.Millisecond); r.Status != "UNAVAILABLE" || r.Reason != "timeout" {
		t.Fatalf("timeout: %+v", r)
	}
}

func TestFilesSensitiveRootNeedsApproval(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("files")
	fc := pb.NewFilesClient(p.conn)
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: e.share}); err != nil {
		t.Fatalf("list share: %v", err)
	}
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: e.private}); code(err) != codes.PermissionDenied {
		t.Fatalf("sensitive without approval: %v", err)
	}
	if _, err := fc.List(p.approve("/laptoplink.v1.Files/List"), &pb.ListRequest{Path: e.private}); err != nil {
		t.Fatalf("sensitive with approval: %v", err)
	}
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: filepath.Join(e.share, "..", "private")}); code(err) != codes.PermissionDenied {
		t.Fatalf("dot-dot escape: %v", err)
	}
	// download an allowed file
	st, err := fc.Download(context.Background(), &pb.DownloadRequest{Path: filepath.Join(e.share, "hello.txt")})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.Recv()
	if err != nil || string(c.Data) != "hello" || c.TotalSize != 5 {
		t.Fatalf("download: %v %+v", err, c)
	}
	// uploads: read-only config and no files:write grant
	up, _ := fc.Upload(p.approve("/laptoplink.v1.Files/Upload"))
	up.Send(&pb.UploadChunk{Msg: &pb.UploadChunk_Header{Header: &pb.UploadHeader{Path: filepath.Join(e.share, "new.txt")}}})
	if _, err := up.CloseAndRecv(); code(err) != codes.PermissionDenied {
		t.Fatalf("upload without grant: %v", err)
	}
}

func TestUploadWithGrantAndApproval(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("files", "files:write")
	fc := pb.NewFilesClient(p.conn)
	dest := filepath.Join(e.share, "new.txt")
	send := func(ctx context.Context) error {
		up, err := fc.Upload(ctx)
		if err != nil {
			return err
		}
		up.Send(&pb.UploadChunk{Msg: &pb.UploadChunk_Header{Header: &pb.UploadHeader{Path: dest, Size: 3}}})
		up.Send(&pb.UploadChunk{Msg: &pb.UploadChunk_Data{Data: []byte("abc")}})
		_, err = up.CloseAndRecv()
		return err
	}
	if err := send(context.Background()); code(err) != codes.PermissionDenied {
		t.Fatalf("upload without approval: %v", err)
	}
	if err := send(p.approve("/laptoplink.v1.Files/Upload")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "abc" {
		t.Fatalf("file content %q", b)
	}
	if err := send(p.approve("/laptoplink.v1.Files/Upload")); code(err) != codes.AlreadyExists {
		t.Fatalf("overwrite: %v", err)
	}
}

func TestCommandsApproval(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("commands")
	cc := pb.NewCommandsClient(p.conn)
	if _, err := cc.Run(context.Background(), &pb.RunRequest{Name: "risky"}); code(err) != codes.PermissionDenied {
		t.Fatalf("risky without approval: %v", err)
	}
	r, err := cc.Run(p.approve("/laptoplink.v1.Commands/Run"), &pb.RunRequest{Name: "risky"})
	if err != nil || r.Output != "ran" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestPhoneUnlockNeedsApproval(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("power", "unlock")
	sys := pb.NewSystemClient(p.conn)
	if _, err := sys.Unlock(context.Background(), &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("unlock without approval: %v", err)
	}
	if _, err := sys.Unlock(p.approve("/laptoplink.v1.System/Unlock"), &pb.Empty{}); err != nil {
		t.Fatalf("unlock with approval: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.powered) != 1 || e.powered[0] != "loginctl unlock-session" {
		t.Fatalf("ran %v", e.powered)
	}
	noPerm := e.newPhone("ping")
	if _, err := pb.NewSystemClient(noPerm.conn).Unlock(noPerm.approve("/laptoplink.v1.System/Unlock"), &pb.Empty{}); code(err) != codes.PermissionDenied {
		t.Fatalf("unlock without permission: %v", err)
	}
}

func TestFilesNeedApprovalWhileLocked(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("files")
	fc := pb.NewFilesClient(p.conn)
	e.locked.Store(true)
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: e.share}); code(err) != codes.PermissionDenied {
		t.Fatalf("locked, no approval: %v", err)
	}
	if _, err := fc.List(p.approve("/laptoplink.v1.Files/List"), &pb.ListRequest{Path: e.share}); err != nil {
		t.Fatalf("locked, approved: %v", err)
	}
	// the fingerprint above opened a grant window: no second fingerprint while locked
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: e.share}); err != nil {
		t.Fatalf("within the grant window: %v", err)
	}
	e.files.Revoke(p.deviceID)
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: e.share}); code(err) != codes.PermissionDenied {
		t.Fatalf("after revoke: %v", err)
	}
	e.locked.Store(false)
	if _, err := fc.List(context.Background(), &pb.ListRequest{Path: e.share}); err != nil {
		t.Fatalf("unlocked: %v", err)
	}
}

func TestInboxLinksAndFiles(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("files")
	ic := pb.NewInboxClient(p.conn)
	ctx := context.Background()
	if _, err := ic.SendLink(ctx, &pb.Link{Url: "file:///etc/passwd"}); code(err) != codes.InvalidArgument {
		t.Fatalf("bad link: %v", err)
	}
	if _, err := ic.SendLink(ctx, &pb.Link{Url: "https://example.com/x"}); err != nil {
		t.Fatalf("link: %v", err)
	}
	e.mu.Lock()
	if len(e.opened) != 1 || e.opened[0] != "https://example.com/x" {
		t.Fatalf("opened %v", e.opened)
	}
	e.mu.Unlock()

	recv := func(c context.Context, name string) (*pb.UploadReply, error) {
		st, err := ic.Receive(c)
		if err != nil {
			return nil, err
		}
		st.Send(&pb.UploadChunk{Msg: &pb.UploadChunk_Header{Header: &pb.UploadHeader{Path: name, Size: 5}}})
		st.Send(&pb.UploadChunk{Msg: &pb.UploadChunk_Data{Data: []byte("hello")}})
		return st.CloseAndRecv()
	}
	e.inbox.RequireApproval = true
	if _, err := recv(ctx, "a.txt"); code(err) != codes.PermissionDenied {
		t.Fatalf("receive without approval: %v", err)
	}
	e.inbox.RequireApproval = false
	if r, err := recv(ctx, "plain.txt"); err != nil || filepath.Base(r.Path) != "plain.txt" {
		t.Fatalf("receive without approval when not required: %v %v", r, err)
	}
	e.inbox.RequireApproval = true
	r, err := recv(p.approve("/laptoplink.v1.Inbox/Receive"), "../../evil.txt")
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	if filepath.Dir(r.Path) != e.inbox.Dir || filepath.Base(r.Path) != "evil.txt" {
		t.Fatalf("saved outside inbox: %s", r.Path)
	}

	// laptop -> phone
	src := filepath.Join(e.share, "hello.txt")
	id, err := e.inbox.PushFile(src)
	if err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sub, err := ic.Subscribe(cctx, &pb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	it, err := sub.Recv()
	if err != nil || it.Id != id || it.Kind != pb.InboxItem_FILE {
		t.Fatalf("subscribe: %v %v", it, err)
	}
	fs, err := ic.Fetch(ctx, &pb.FetchRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := fs.Recv()
	if err != nil || string(ch.Data) != "hello" {
		t.Fatalf("fetch: %v %v", ch, err)
	}
	if st, _ := ic.Fetch(ctx, &pb.FetchRequest{Id: "nope"}); st != nil {
		if _, err := st.Recv(); code(err) != codes.NotFound {
			t.Fatalf("unknown id: %v", err)
		}
	}
	noFiles := e.newPhone("ping")
	if _, err := pb.NewInboxClient(noFiles.conn).SendLink(ctx, &pb.Link{Url: "https://a.b"}); code(err) != codes.PermissionDenied {
		t.Fatalf("no files perm: %v", err)
	}
}

func TestDesktopTunnelNeedsPermissionAndApproval(t *testing.T) {
	e := newEnv(t)
	rc := func(p *phone) pb.RemoteClient { return pb.NewRemoteClient(p.conn) }
	const m = "/laptoplink.v1.Remote/Desktop"

	p := e.newPhone("remote")
	st, _ := rc(p).Desktop(context.Background())
	if _, err := st.Recv(); code(err) != codes.PermissionDenied {
		t.Fatalf("no approval: %v", err)
	}
	st, err := rc(p).Desktop(p.approve(m))
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.Recv()
	if err != nil || first.GetPassword() != "secret12" {
		t.Fatalf("password: %v %v", first, err)
	}
	greet, err := st.Recv()
	if err != nil || !strings.HasPrefix(string(greet.GetData()), "RFB 003.008") {
		t.Fatalf("greeting: %v %v", greet, err)
	}
	st.Send(&pb.TunnelIn{Data: []byte("ping")})
	echo, err := st.Recv()
	if err != nil || string(echo.GetData()) != "ping" {
		t.Fatalf("echo: %v %v", echo, err)
	}
	st.CloseSend()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		n := len(e.grdctl)
		e.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.mu.Lock()
	got := strings.Join(e.grdctl, ",")
	e.mu.Unlock()
	if got != "vnc enable,vnc disable" {
		t.Fatalf("grdctl calls: %q", got)
	}

	other := e.newPhone("ping")
	st2, _ := rc(other).Desktop(other.approve(m))
	if _, err := st2.Recv(); code(err) != codes.PermissionDenied {
		t.Fatalf("no remote permission: %v", err)
	}
}

func TestShellOverGRPC(t *testing.T) {
	e := newEnv(t)
	p := e.newPhone("shell")
	const m = "/laptoplink.v1.Remote/Shell"
	st0, _ := pb.NewRemoteClient(p.conn).Shell(context.Background())
	if _, err := st0.Recv(); code(err) != codes.PermissionDenied {
		t.Fatalf("no approval: %v", err)
	}
	ctx, cancel := context.WithTimeout(p.approve(m), 10*time.Second)
	defer cancel()
	st, err := pb.NewRemoteClient(p.conn).Shell(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.Send(&pb.ShellIn{Msg: &pb.ShellIn_Start{Start: &pb.ShellStart{Rows: 24, Cols: 80}}})
	st.Send(&pb.ShellIn{Msg: &pb.ShellIn_Data{Data: []byte("echo LL_$((20+22))\nexit 3\n")}})
	var out strings.Builder
	exitCode := int32(-99)
	for {
		m, err := st.Recv()
		if err != nil {
			break
		}
		out.Write(m.GetData())
		if m.GetExited() {
			exitCode = m.GetExitCode()
			break
		}
	}
	if !strings.Contains(out.String(), "LL_42") {
		if _, err := os.Stat("/dev/ptmx"); err != nil {
			t.Skip("no pty")
		}
		t.Fatalf("output %q", out.String())
	}
	if exitCode != 3 {
		t.Fatalf("exit code %d", exitCode)
	}
}
