package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/inbox"
)

const token = "0123456789abcdef0123456789abcdef"

type env struct {
	srv   *httptest.Server
	dir   string
	inbox *inbox.Plugin
	paths config.Paths
	host  string
}

func newEnv(t *testing.T) *env {
	dir := t.TempDir()
	paths := config.Paths{ConfigFile: filepath.Join(dir, "config.toml"), DataDir: dir, RuntimeDir: dir}
	ib := inbox.New(config.InboxConfig{Dir: filepath.Join(dir, "inbox")}, 1, audit.Nop{})
	admin := http.NewServeMux()
	admin.HandleFunc("/v1/devices", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`[]`)) })
	s := New(Deps{Addr: "127.0.0.1:0", Token: token, Admin: admin, Inbox: ib, Paths: paths, Version: "t", Audit: audit.Nop{}})
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	t.Cleanup(s.Close)
	return &env{dir: dir, inbox: ib, paths: paths, host: s.Addr(), srv: &httptest.Server{URL: "http://" + s.Addr()}}
}

func (e *env) do(t *testing.T, method, path string, body []byte, hdr map[string]string) *http.Response {
	req, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func auth() map[string]string { return map[string]string{"Authorization": "Bearer " + token} }

func TestAuthAndHost(t *testing.T) {
	e := newEnv(t)
	if r := e.do(t, "GET", "/", nil, nil); r.StatusCode != 200 {
		t.Fatalf("static page: %d", r.StatusCode)
	}
	if csp := e.do(t, "GET", "/", nil, nil).Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("csp: %q", csp)
	}
	for _, h := range []map[string]string{nil, {"Authorization": "Bearer wrong"}, {"Authorization": token}} {
		if r := e.do(t, "GET", "/api/v1/devices", nil, h); r.StatusCode != 401 {
			t.Errorf("headers %v: %d", h, r.StatusCode)
		}
	}
	if r := e.do(t, "GET", "/api/v1/devices", nil, auth()); r.StatusCode != 200 {
		t.Fatalf("authorised: %d", r.StatusCode)
	}
	// DNS rebinding: a foreign Host header is refused even with the token.
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/devices", nil)
	req.Host = "evil.example:7444"
	req.Header.Set("Authorization", "Bearer "+token)
	res, _ := http.DefaultClient.Do(req)
	if res.StatusCode != 403 {
		t.Fatalf("foreign host: %d", res.StatusCode)
	}
	if r := e.do(t, "POST", "/", nil, nil); r.StatusCode != 405 {
		t.Fatalf("POST to static: %d", r.StatusCode)
	}
}

func TestLoopbackOnly(t *testing.T) {
	s := New(Deps{Addr: "0.0.0.0:0", Token: token})
	if err := s.Listen(); err == nil {
		t.Fatal("non-loopback address accepted")
	}
}

func TestQR(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "GET", "/api/qr?d=laptoplink%3A%2F%2Fpair%3Fv%3D1", nil, auth())
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("%d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
	if r := e.do(t, "GET", "/api/qr?d=https%3A%2F%2Fevil", nil, auth()); r.StatusCode != 400 {
		t.Fatalf("foreign payload: %d", r.StatusCode)
	}
}

func TestSendAndReceive(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "PUT", "/api/send/file?name=..%2F..%2Fa.txt", []byte("hello"), auth())
	if r.StatusCode != 200 {
		t.Fatalf("send: %d", r.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(e.inbox.Dir, ".outbox", "a.txt")); err != nil {
		t.Fatalf("not stored in the outbox: %v", err)
	}
	if r := e.do(t, "PUT", "/api/send/file?name=big.bin", bytes.Repeat([]byte("x"), 2<<20), auth()); r.StatusCode != 400 {
		t.Fatalf("over max size: %d", r.StatusCode)
	}
	if r := e.do(t, "POST", "/api/send/link", []byte(`{"url":"https://example.com"}`), auth()); r.StatusCode != 200 {
		t.Fatalf("link: %d", r.StatusCode)
	}
	if r := e.do(t, "POST", "/api/send/link", []byte(`{"url":"file:///etc/passwd"}`), auth()); r.StatusCode != 400 {
		t.Fatalf("bad link: %d", r.StatusCode)
	}

	os.WriteFile(filepath.Join(e.inbox.Dir, "photo.jpg"), []byte("jpeg"), 0o600)
	os.WriteFile(filepath.Join(e.inbox.Dir, ".hidden"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(e.inbox.Dir, "links.txt"), []byte("2026-01-01T10:00:00Z\thttps://a.b/c\n"), 0o600)
	os.WriteFile(filepath.Join(e.dir, "secret.txt"), []byte("secret"), 0o600)
	os.Symlink(filepath.Join(e.dir, "secret.txt"), filepath.Join(e.inbox.Dir, "link.txt"))

	var list struct {
		Files []fileInfo `json:"files"`
		Links []linkInfo `json:"links"`
	}
	res := e.do(t, "GET", "/api/received", nil, auth())
	json.NewDecoder(res.Body).Decode(&list)
	if len(list.Files) != 1 || list.Files[0].Name != "photo.jpg" || len(list.Links) != 1 || list.Links[0].URL != "https://a.b/c" {
		t.Fatalf("%+v", list)
	}
	if r := e.do(t, "GET", "/api/received/photo.jpg", nil, auth()); r.StatusCode != 200 {
		t.Fatalf("download: %d", r.StatusCode)
	}
	for _, bad := range []string{"..%2Fsecret.txt", "link.txt", ".hidden", "nothing"} {
		if r := e.do(t, "GET", "/api/received/"+bad, nil, auth()); r.StatusCode != 404 {
			t.Errorf("%s: %d", bad, r.StatusCode)
		}
	}
	if r := e.do(t, "DELETE", "/api/received/photo.jpg", nil, auth()); r.StatusCode != 200 {
		t.Fatalf("delete: %d", r.StatusCode)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	e := newEnv(t)
	var s Settings
	json.NewDecoder(e.do(t, "GET", "/api/settings", nil, auth()).Body).Decode(&s)
	if s.FilesApproval != "locked" || s.FilesApprovalMinutes != 10 || len(s.FilesAllow) == 0 {
		t.Fatalf("defaults: %+v", s)
	}
	s.FilesAllow = []string{"~/Documents", " ", "~/Music"}
	s.FilesApproval = "never"
	s.DefaultPermissions = []string{"ping", "files"}
	body, _ := json.Marshal(s)
	if r := e.do(t, "PUT", "/api/settings", body, auth()); r.StatusCode != 200 {
		t.Fatalf("save: %d", r.StatusCode)
	}
	c, err := config.Load(e.paths)
	if err != nil || c.Files.Approval != "never" || len(c.Files.Allow) != 2 || len(c.Agent.DefaultPermissions) != 2 {
		t.Fatalf("%+v %v", c, err)
	}
	s.FilesApproval = "sometimes"
	body, _ = json.Marshal(s)
	if r := e.do(t, "PUT", "/api/settings", body, auth()); r.StatusCode != 400 {
		t.Fatalf("bad approval accepted: %d", r.StatusCode)
	}
	s.FilesApproval = "locked"
	s.DefaultPermissions = []string{"root"}
	body, _ = json.Marshal(s)
	if r := e.do(t, "PUT", "/api/settings", body, auth()); r.StatusCode != 400 {
		t.Fatalf("unknown permission accepted: %d", r.StatusCode)
	}
	// the earlier file was kept as a backup on the second save
	body, _ = json.Marshal(Settings{FilesApproval: "locked", FilesMaxMB: 5, UnlockTimeout: 10, DefaultPermissions: []string{"ping"}})
	e.do(t, "PUT", "/api/settings", body, auth())
	if _, err := os.Stat(e.paths.ConfigFile + ".bak"); err != nil {
		t.Fatalf("no backup: %v", err)
	}
}

func TestTokenFile(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadOrCreateToken(dir)
	if err != nil || len(a) != 64 {
		t.Fatalf("%q %v", a, err)
	}
	if b, _ := LoadOrCreateToken(dir); b != a {
		t.Fatal("token changed")
	}
	st, _ := os.Stat(filepath.Join(dir, "ui.token"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}
