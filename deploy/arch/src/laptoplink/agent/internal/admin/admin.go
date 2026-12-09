// Package admin is the local control API that agentctl uses (Unix socket, mode 0600).
package admin

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/pairing"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
)

type PairRequest struct {
	Name  string   `json:"name"`
	Perms []string `json:"perms"`
}

type PairResponse struct {
	Payload       string   `json:"payload"`
	ExpiresUnix   int64    `json:"expires_unix"`
	CAFingerprint string   `json:"ca_fingerprint"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	Permissions   []string `json:"permissions"`
}

type Device struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	CertSerial  string   `json:"cert_serial"`
	Permissions []string `json:"permissions"`
	CreatedUnix int64    `json:"created_at"`
	LastSeen    int64    `json:"last_seen_at"`
	RevokedUnix int64    `json:"revoked_at"`
	Connected   bool     `json:"connected"`
}

type UnlockState struct {
	Enabled     bool `json:"enabled"`
	Subscribers int  `json:"subscribers"`
}

type Status struct {
	Version       string `json:"version"`
	Host          string `json:"host"`
	Listen        string `json:"listen"`
	CAFingerprint string `json:"ca_fingerprint"`
	Devices       int    `json:"devices"`
	Connected     int    `json:"connected"`
	Unlock        bool   `json:"unlock_enabled"`
}

type Kicker interface {
	Kick(id string) int
	Connected(id string) bool
}

type UnlockControl interface {
	Enabled() bool
	SetEnabled(bool) error
	Subscribers() int
}

// Pusher queues links and files for the phone.
type Pusher interface {
	PushLink(url string) error
	PushFile(path string) (string, error)
}

type Deps struct {
	Inbox         Pusher
	Path          string
	Registry      *registry.Registry
	Pairing       *pairing.Manager
	Sessions      Kicker
	Unlock        UnlockControl
	Audit         audit.Logger
	Host          string
	Port          int
	Listen        string
	Version       string
	CAFingerprint string
}

type Server struct {
	d  Deps
	hs *http.Server
	l  net.Listener
}

func New(d Deps) *Server {
	s := &Server{d: d}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", s.pair)
	mux.HandleFunc("GET /v1/devices", s.devices)
	mux.HandleFunc("POST /v1/devices/{id}/revoke", s.revoke)
	mux.HandleFunc("POST /v1/devices/{id}/perms", s.perms)
	mux.HandleFunc("GET /v1/unlock", s.unlockGet)
	mux.HandleFunc("POST /v1/unlock", s.unlockSet)
	mux.HandleFunc("GET /v1/status", s.status)
	mux.HandleFunc("POST /v1/send", s.send)
	s.hs = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return s
}

// Handler returns the JSON API so another front end (the Control Center) can serve it too.
func (s *Server) Handler() http.Handler { return s.hs.Handler }

func (s *Server) Listen() error {
	if err := os.MkdirAll(filepath.Dir(s.d.Path), 0o700); err != nil {
		return err
	}
	os.Remove(s.d.Path)
	old := syscall.Umask(0o177)
	l, err := net.Listen("unix", s.d.Path)
	syscall.Umask(old)
	if err != nil {
		return err
	}
	os.Chmod(s.d.Path, 0o600)
	s.l = l
	return nil
}

func (s *Server) Serve() error { return s.hs.Serve(s.l) }
func (s *Server) Close() {
	s.hs.Shutdown(context.Background())
	os.Remove(s.d.Path)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var req PairRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		fail(w, 400, "name is required")
		return
	}
	tok, exp, perms, err := s.d.Pairing.NewToken(req.Name, req.Perms)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, Action: "pair-token", Result: "ok", Detail: req.Name})
	writeJSON(w, 200, PairResponse{Payload: s.d.Pairing.Payload(tok), ExpiresUnix: exp.Unix(), CAFingerprint: s.d.CAFingerprint, Host: s.d.Host, Port: s.d.Port, Permissions: perms})
}

func (s *Server) toDevice(d registry.Device) Device {
	out := Device{ID: d.ID, Name: d.Name, CertSerial: d.CertSerial, Permissions: d.Permissions, CreatedUnix: d.CreatedAt.Unix(), Connected: s.d.Sessions.Connected(d.ID)}
	if !d.LastSeenAt.IsZero() {
		out.LastSeen = d.LastSeenAt.Unix()
	}
	if d.Revoked() {
		out.RevokedUnix = d.RevokedAt.Unix()
	}
	return out
}

func (s *Server) devices(w http.ResponseWriter, _ *http.Request) {
	list, err := s.d.Registry.List()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []Device{}
	for _, d := range list {
		out = append(out, s.toDevice(d))
	}
	writeJSON(w, 200, out)
}

// resolve accepts a full id or a unique prefix of at least 4 characters.
func (s *Server) resolve(id string) (registry.Device, string) {
	if d, err := s.d.Registry.Get(id); err == nil {
		return d, ""
	}
	if len(id) < 4 {
		return registry.Device{}, "no such device"
	}
	list, _ := s.d.Registry.List()
	var found []registry.Device
	for _, d := range list {
		if strings.HasPrefix(d.ID, id) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 0:
		return registry.Device{}, "no such device"
	case 1:
		return found[0], ""
	}
	return registry.Device{}, "ambiguous id prefix"
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	d, msg := s.resolve(r.PathValue("id"))
	if msg != "" {
		fail(w, 404, msg)
		return
	}
	if err := s.d.Registry.Revoke(d.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	kicked := s.d.Sessions.Kick(d.ID)
	s.d.Audit.Log(audit.Event{Kind: audit.Revoke, DeviceID: d.ID, Action: "admin", Result: "ok", Detail: d.Name})
	writeJSON(w, 200, map[string]any{"id": d.ID, "name": d.Name, "connections_closed": kicked})
}

func (s *Server) perms(w http.ResponseWriter, r *http.Request) {
	d, msg := s.resolve(r.PathValue("id"))
	if msg != "" {
		fail(w, 404, msg)
		return
	}
	var req struct {
		Permissions []string `json:"permissions"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, 400, "bad body")
		return
	}
	if err := config.ValidatePermissions(req.Permissions); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := s.d.Registry.SetPermissions(d.ID, req.Permissions); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, DeviceID: d.ID, Action: "perms", Result: "ok", Detail: strings.Join(req.Permissions, ",")})
	writeJSON(w, 200, map[string]any{"id": d.ID, "permissions": req.Permissions})
}

func (s *Server) unlockGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, UnlockState{Enabled: s.d.Unlock.Enabled(), Subscribers: s.d.Unlock.Subscribers()})
}

func (s *Server) unlockSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		fail(w, 400, "bad body")
		return
	}
	if err := s.d.Unlock.SetEnabled(req.Enabled); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, Action: "unlock-toggle", Result: map[bool]string{true: "enabled", false: "disabled"}[req.Enabled]})
	s.unlockGet(w, r)
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	list, _ := s.d.Registry.List()
	st := Status{Version: s.d.Version, Host: s.d.Host, Listen: s.d.Listen, CAFingerprint: s.d.CAFingerprint, Unlock: s.d.Unlock.Enabled()}
	for _, d := range list {
		if d.Revoked() {
			continue
		}
		st.Devices++
		if s.d.Sessions.Connected(d.ID) {
			st.Connected++
		}
	}
	writeJSON(w, 200, st)
}

func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL  string `json:"url"`
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || (req.URL == "") == (req.Path == "") {
		fail(w, 400, "give exactly one of url or path")
		return
	}
	if s.d.Inbox == nil {
		fail(w, 500, "inbox not available")
		return
	}
	var err error
	what := req.URL
	if req.URL != "" {
		err = s.d.Inbox.PushLink(req.URL)
	} else {
		what = req.Path
		_, err = s.d.Inbox.PushFile(req.Path)
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.d.Audit.Log(audit.Event{Kind: audit.Admin, Action: "send", Result: "queued", Detail: what})
	writeJSON(w, 200, map[string]string{"queued": what})
}
