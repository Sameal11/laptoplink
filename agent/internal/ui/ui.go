// Package ui is the laptop-side Control Center: a small web app served on 127.0.0.1 only.
//
// Protection: every /api request needs "Authorization: Bearer <token>" (the token lives in a 0600 file, so
// only your own user can read it; a web page on another site cannot add that header without a CORS
// preflight, which this server never allows) and a Host header that names the loopback address (blocks DNS
// rebinding). The pages themselves are static and contain no secrets.
package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/inbox"
)

//go:embed web
var webFS embed.FS

type Deps struct {
	Addr    string       // 127.0.0.1:7444
	Token   string       // required bearer token
	Admin   http.Handler // the /v1 admin API, mounted at /api/v1
	Inbox   *inbox.Plugin
	Paths   config.Paths
	Version string
	Restart func() // restarts the agent after settings change; may be nil
	Audit   audit.Logger
}

type Server struct {
	d  Deps
	hs *http.Server
	l  net.Listener
}

// LoadOrCreateToken returns the UI token stored in dir/ui.token, creating it on first use.
func LoadOrCreateToken(dir string) (string, error) {
	p := filepath.Join(dir, "ui.token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return tok, os.WriteFile(p, []byte(tok+"\n"), 0o600)
}

func New(d Deps) *Server {
	s := &Server{d: d}
	s.hs = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return s
}

func (s *Server) Listen() error {
	host, _, err := net.SplitHostPort(s.d.Addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errors.New("ui.addr must be a loopback address such as 127.0.0.1:7444")
	}
	l, err := net.Listen("tcp", s.d.Addr)
	if err != nil {
		return err
	}
	s.l = l
	return nil
}

func (s *Server) Addr() string { return s.l.Addr().String() }
func (s *Server) Serve() error { return s.hs.Serve(s.l) }
func (s *Server) Close()       { s.hs.Shutdown(context.Background()) }

const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.Handle("/api/v1/", http.StripPrefix("/api", s.d.Admin))
	api.HandleFunc("GET /api/info", s.info)
	api.HandleFunc("GET /api/qr", s.qr)
	api.HandleFunc("GET /api/received", s.received)
	api.HandleFunc("GET /api/received/{name}", s.receivedFile)
	api.HandleFunc("DELETE /api/received/{name}", s.receivedDelete)
	api.HandleFunc("PUT /api/send/file", s.sendFile)
	api.HandleFunc("POST /api/send/link", s.sendLink)
	api.HandleFunc("GET /api/settings", s.settingsGet)
	api.HandleFunc("PUT /api/settings", s.settingsPut)
	api.HandleFunc("POST /api/restart", s.restart)
	api.HandleFunc("GET /api/logs", s.logs)

	sub, _ := fs.Sub(webFS, "web")
	static := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if !s.hostOK(r.Host) {
			http.Error(w, "bad host", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if !s.tokenOK(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			api.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		static.ServeHTTP(w, r)
	})
}

func (s *Server) hostOK(host string) bool {
	_, port, err := net.SplitHostPort(s.d.Addr)
	if err != nil {
		return false
	}
	// The listener may use port 0 in tests; accept whatever port it actually has.
	if s.l != nil {
		_, port, _ = net.SplitHostPort(s.l.Addr().String())
	}
	return host == "127.0.0.1:"+port || host == "localhost:"+port
}

func (s *Server) tokenOK(r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && len(got) > 0 && subtle.ConstantTimeCompare([]byte(got), []byte(s.d.Token)) == 1
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) info(w http.ResponseWriter, _ *http.Request) {
	host, _ := os.Hostname()
	writeJSON(w, 200, map[string]any{
		"version": s.d.Version, "hostname": host, "inbox_dir": s.d.Inbox.Dir,
		"config_file": s.d.Paths.ConfigFile, "known_permissions": config.KnownPermissions,
	})
}

// qr draws the pairing payload as a PNG.
func (s *Server) qr(w http.ResponseWriter, r *http.Request) {
	d := r.URL.Query().Get("d")
	if !strings.HasPrefix(d, "laptoplink://pair?") || len(d) > 1200 {
		fail(w, 400, "not a pairing payload")
		return
	}
	png, err := qrcode.Encode(d, qrcode.Medium, 360)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}

// ---- files received from the phone, and files/links sent to it ----

type fileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Time int64  `json:"time"`
}

type linkInfo struct {
	Time string `json:"time"`
	URL  string `json:"url"`
}

func (s *Server) received(w http.ResponseWriter, _ *http.Request) {
	out := struct {
		Dir   string     `json:"dir"`
		Files []fileInfo `json:"files"`
		Links []linkInfo `json:"links"`
	}{Dir: s.d.Inbox.Dir, Files: []fileInfo{}, Links: []linkInfo{}}
	ents, _ := os.ReadDir(s.d.Inbox.Dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") || e.Name() == "links.txt" || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err == nil {
			out.Files = append(out.Files, fileInfo{Name: e.Name(), Size: info.Size(), Time: info.ModTime().Unix()})
		}
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Time > out.Files[j].Time })
	if b, err := os.ReadFile(filepath.Join(s.d.Inbox.Dir, "links.txt")); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		for i := len(lines) - 1; i >= 0 && len(out.Links) < 50; i-- {
			if t, u, ok := strings.Cut(lines[i], "\t"); ok {
				out.Links = append(out.Links, linkInfo{Time: t, URL: u})
			}
		}
	}
	writeJSON(w, 200, out)
}

// receivedPath resolves a name inside the inbox folder: no separators, a regular file, never a symlink.
func (s *Server) receivedPath(name string) (string, bool) {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return "", false
	}
	p := filepath.Join(s.d.Inbox.Dir, name)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	return p, true
}

func (s *Server) receivedFile(w http.ResponseWriter, r *http.Request) {
	p, ok := s.receivedPath(r.PathValue("name"))
	if !ok {
		fail(w, 404, "no such file")
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, p)
}

func (s *Server) receivedDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := s.receivedPath(r.PathValue("name"))
	if !ok {
		fail(w, 404, "no such file")
		return
	}
	if err := os.Remove(p); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// sendFile takes a file from the browser (PUT body, name in ?name=) and queues it for the phone.
func (s *Server) sendFile(w http.ResponseWriter, r *http.Request) {
	name, err := inbox.SafeName(r.URL.Query().Get("name"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	dir := filepath.Join(s.d.Inbox.Dir, ".outbox")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(w, 500, "cannot create the outbox")
		return
	}
	tmp, err := os.CreateTemp(dir, ".up-*")
	if err != nil {
		fail(w, 500, "cannot create a temp file")
		return
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, s.d.Inbox.MaxBytes))
	tmp.Close()
	if err != nil || n == 0 {
		fail(w, 400, "upload failed or empty (too large?)")
		return
	}
	dst := inbox.UniquePath(dir, name)
	if err := os.Rename(tmp.Name(), dst); err != nil {
		fail(w, 500, "cannot store the file")
		return
	}
	if _, err := s.d.Inbox.PushFile(dst); err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, Action: "ui-send-file", Result: "queued", Detail: name})
	writeJSON(w, 200, map[string]any{"queued": filepath.Base(dst), "size": n})
}

func (s *Server) sendLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if err := s.d.Inbox.PushLink(req.URL); err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, Action: "ui-send-link", Result: "queued", Detail: req.URL})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- settings ----

type Settings struct {
	FilesAllow           []string `json:"files_allow"`
	FilesSensitive       []string `json:"files_sensitive"`
	FilesDeny            []string `json:"files_deny"`
	FilesReadOnly        bool     `json:"files_read_only"`
	FilesMaxMB           int      `json:"files_max_mb"`
	FilesApproval        string   `json:"files_approval"`
	FilesApprovalMinutes int      `json:"files_approval_minutes"`
	InboxDir             string   `json:"inbox_dir"`
	InboxOpenLinks       bool     `json:"inbox_open_links"`
	InboxRequireApproval bool     `json:"inbox_require_approval"`
	ManageVNC            bool     `json:"manage_vnc"`
	UnlockEnabled        bool     `json:"unlock_enabled"`
	UnlockTimeout        int      `json:"unlock_timeout_seconds"`
	DefaultPermissions   []string `json:"default_permissions"`
}

func toSettings(c *config.Config) Settings {
	return Settings{
		FilesAllow: c.Files.Allow, FilesSensitive: c.Files.Sensitive, FilesDeny: c.Files.Deny,
		FilesReadOnly: c.Files.ReadOnly, FilesMaxMB: c.Files.MaxFileMB, FilesApproval: c.Files.Approval,
		FilesApprovalMinutes: c.Files.ApprovalMinutes, InboxDir: c.Inbox.Dir, InboxOpenLinks: c.Inbox.OpenLinks,
		InboxRequireApproval: c.Inbox.RequireApproval, ManageVNC: c.Remote.ManageVNC,
		UnlockEnabled: c.Unlock.Enabled, UnlockTimeout: c.Unlock.TimeoutSeconds, DefaultPermissions: c.Agent.DefaultPermissions,
	}
}

func clean(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (s *Server) settingsGet(w http.ResponseWriter, _ *http.Request) {
	c, err := config.Load(s.d.Paths)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, toSettings(c))
}

func (s *Server) settingsPut(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	c, err := config.Load(s.d.Paths)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := config.ValidatePermissions(in.DefaultPermissions); err != nil {
		fail(w, 400, err.Error())
		return
	}
	c.Files.Allow, c.Files.Sensitive, c.Files.Deny = clean(in.FilesAllow), clean(in.FilesSensitive), clean(in.FilesDeny)
	c.Files.ReadOnly, c.Files.MaxFileMB, c.Files.Approval, c.Files.ApprovalMinutes = in.FilesReadOnly, in.FilesMaxMB, in.FilesApproval, in.FilesApprovalMinutes
	if strings.TrimSpace(in.InboxDir) != "" {
		c.Inbox.Dir = strings.TrimSpace(in.InboxDir)
	}
	c.Inbox.OpenLinks, c.Inbox.RequireApproval, c.Remote.ManageVNC = in.InboxOpenLinks, in.InboxRequireApproval, in.ManageVNC
	c.Unlock.Enabled, c.Unlock.TimeoutSeconds = in.UnlockEnabled, in.UnlockTimeout
	c.Agent.DefaultPermissions = in.DefaultPermissions
	if c.Files.ApprovalMinutes < 0 {
		fail(w, 400, "approval_minutes cannot be negative")
		return
	}
	if err := c.Save(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, Action: "ui-settings", Result: "saved"})
	writeJSON(w, 200, map[string]string{"saved": s.d.Paths.ConfigFile, "note": "restart the agent to apply"})
}

func (s *Server) restart(w http.ResponseWriter, _ *http.Request) {
	if s.d.Restart == nil {
		fail(w, 501, "restart not available")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	go func() { time.Sleep(300 * time.Millisecond); s.d.Restart() }()
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "journalctl", "--user", "-u", "laptoplink-agent", "-n", "150", "--no-pager", "-o", "short").CombinedOutput()
	if err != nil && len(out) == 0 {
		out = []byte("journalctl is not available: " + err.Error())
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(out)
}
