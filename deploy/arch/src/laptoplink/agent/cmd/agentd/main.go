// Command agentd is the laptoplink agent: it serves the phone API over mutual TLS.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Sameal11/laptoplink/agent/internal/admin"
	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/ca"
	"github.com/Sameal11/laptoplink/agent/internal/config"
	"github.com/Sameal11/laptoplink/agent/internal/netbind"
	"github.com/Sameal11/laptoplink/agent/internal/pairing"
	"github.com/Sameal11/laptoplink/agent/internal/pamsock"
	"github.com/Sameal11/laptoplink/agent/internal/plugins"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/audio"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/clipboard"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/commands"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/files"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/inbox"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/media"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/notifications"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/power"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/remote"
	"github.com/Sameal11/laptoplink/agent/internal/registry"
	"github.com/Sameal11/laptoplink/agent/internal/server"
	"github.com/Sameal11/laptoplink/agent/internal/ui"
)

var version = "0.1.0"

func main() {
	log.SetFlags(0)
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("agentd", version)
		return
	}
	if err := run(); err != nil {
		log.Fatalf("agentd: %v", err)
	}
}

func run() error {
	paths := config.ResolvePaths()
	cfg, err := config.Load(paths)
	if err != nil {
		return err
	}
	for _, d := range []string{paths.DataDir, paths.RuntimeDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	al := audit.NewSlog()
	reg, err := registry.Open(paths.RegistryFile())
	if err != nil {
		return fmt.Errorf("registry: %w", err)
	}
	defer reg.Close()

	osHost, _ := os.Hostname()
	dnsName := cfg.Agent.Hostname
	var tsIPs []net.IP
	if dnsName == "" {
		dnsName, tsIPs = tailscaleSelf()
	}
	if dnsName == "" {
		dnsName = osHost
	}

	authority, err := ca.LoadOrCreate(filepath.Join(paths.DataDir), dnsName)
	if err != nil {
		return fmt.Errorf("ca: %w", err)
	}

	// Decide the bind address: configured, or the Tailscale interface (retry until it exists).
	var bindIP net.IP
	var ifaceIPs []net.IP
	if cfg.Agent.Listen != "" {
		bindIP = net.ParseIP(cfg.Agent.Listen)
		if bindIP == nil {
			return fmt.Errorf("agent.listen %q is not an IP address", cfg.Agent.Listen)
		}
	} else {
		ifaceIPs, bindIP, err = netbind.Wait(ctx, cfg.Agent.Interface, log.Printf)
		if err != nil {
			return err
		}
	}
	if bindIP.IsUnspecified() {
		return fmt.Errorf("refusing to listen on %s: bind to the tailscale address instead", bindIP)
	}

	dns := uniq(append([]string{dnsName, osHost, "localhost"}, cfg.Agent.ExtraSANs...))
	ips := append([]net.IP{bindIP, net.ParseIP("127.0.0.1")}, ifaceIPs...)
	ips = uniqIP(append(ips, tsIPs...))
	cert, err := authority.EnsureServerCert(dns, ips)
	if err != nil {
		return fmt.Errorf("server cert: %w", err)
	}

	pm := pairing.New(authority, reg, al, dnsName, cfg.Agent.Port, cfg.Agent.DefaultPermissions)
	pol := files.NewPolicy(cfg.Files)
	pw := power.New()
	filesPlugin := files.New(pol, al)
	filesPlugin.Locked = pw.Locked
	inboxPlugin := inbox.New(cfg.Inbox, cfg.Files.MaxFileMB, al)
	if cfg.UI.Notify {
		inboxPlugin.Notify = func(title, body string) {
			exec.Command("notify-send", "-a", "LaptopLink", "-i", "phone", title, body).Start()
		}
	}
	remotePlugin := remote.New(cfg.Remote, filepath.Join(paths.DataDir, "vnc.pass"), al)
	remotePlugin.DisableVNC() // closed until a phone opens the screen
	defer remotePlugin.DisableVNC()
	srv := server.New(server.Options{
		Registry: reg, CA: authority, Cert: cert, Pairing: pm, Audit: al, Hostname: dnsName, Version: version,
		UnlockOn: cfg.Unlock.Enabled,
		Plugins: []plugins.Plugin{
			media.New(), audio.New(), clipboard.New(), commands.New(cfg.Commands, al), notifications.New(), filesPlugin, inboxPlugin, remotePlugin,
		},
		Power: pw,
	})

	addr := net.JoinHostPort(bindIP.String(), strconv.Itoa(cfg.Agent.Port))
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	cur, err := user.Current()
	if err != nil {
		return err
	}
	ps := &pamsock.Server{Path: paths.PamSocket(), Unlock: srv.Unlocker, User: cur.Username, Audit: al}
	if err := ps.Listen(); err != nil {
		return fmt.Errorf("pam socket: %w", err)
	}
	defer ps.Close()
	as := admin.New(admin.Deps{
		Path: paths.AdminSocket(), Registry: reg, Pairing: pm, Sessions: srv.Sessions, Unlock: srv.Unlocker, Inbox: inboxPlugin, Audit: al,
		Host: dnsName, Port: cfg.Agent.Port, Listen: addr, Version: version, CAFingerprint: authority.Fingerprint(),
	})
	if err := as.Listen(); err != nil {
		return fmt.Errorf("admin socket: %w", err)
	}
	defer as.Close()

	if cfg.UI.Enabled {
		token, err := ui.LoadOrCreateToken(paths.DataDir)
		if err != nil {
			return fmt.Errorf("ui token: %w", err)
		}
		us := ui.New(ui.Deps{
			Addr: cfg.UI.Addr, Token: token, Admin: as.Handler(), Inbox: inboxPlugin, Paths: paths, Version: version, Audit: al,
			Restart: func() { exec.Command("systemctl", "--user", "restart", "laptoplink-agent").Run() },
		})
		if err := us.Listen(); err != nil {
			log.Printf("control center disabled: %v", err)
		} else {
			defer us.Close()
			go us.Serve()
			os.WriteFile(filepath.Join(paths.DataDir, "ui.addr"), []byte(us.Addr()+"\n"), 0o600)
			log.Printf("control center on http://%s (run `laptoplink` to open it)", us.Addr())
		}
	}
	go ps.Serve()
	go as.Serve()
	go func() { <-ctx.Done(); srv.GracefulStopTimeout(5 * time.Second) }()

	log.Printf("agentd %s listening on %s as %s (CA %s)", version, addr, dnsName, authority.Fingerprint()[:16])
	if err := srv.Serve(lis); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// tailscaleSelf asks the local tailscale daemon for this machine's MagicDNS name and IPs.
func tailscaleSelf() (string, []net.IP) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tailscale", "status", "--json", "--self").Output()
	if err != nil {
		return "", nil
	}
	var st struct {
		Self struct {
			DNSName      string
			TailscaleIPs []string
		}
	}
	if json.Unmarshal(out, &st) != nil {
		return "", nil
	}
	var ips []net.IP
	for _, s := range st.Self.TailscaleIPs {
		if ip := net.ParseIP(s); ip != nil {
			ips = append(ips, ip)
		}
	}
	return strings.TrimSuffix(st.Self.DNSName, "."), ips
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func uniqIP(in []net.IP) []net.IP {
	seen := map[string]bool{}
	var out []net.IP
	for _, ip := range in {
		if ip != nil && !seen[ip.String()] {
			seen[ip.String()] = true
			out = append(out, ip)
		}
	}
	return out
}
