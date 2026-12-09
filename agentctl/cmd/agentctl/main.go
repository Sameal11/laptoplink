// Command agentctl controls a running laptoplink agent through its local admin socket.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const usage = `agentctl - control the laptoplink agent

  agentctl pair --name NAME [--perms a,b,c]   show a pairing QR code (valid 2 minutes)
  agentctl devices list                        list paired devices
  agentctl devices revoke ID                   revoke a device now
  agentctl devices perms ID a,b,c              replace a device's permissions
  agentctl unlock status|enable|disable        control fingerprint unlock (disable = recovery switch)
  agentctl status                              agent status
  agentctl remote setup|status                 prepare the in-app remote desktop (VNC via gnome-remote-desktop)
  agentctl send <https-link|file>              queue a link or file for the phone
  agentctl logs [-f] [-n N]                    audit log from journald

Global flag: --socket PATH (default $XDG_RUNTIME_DIR/laptoplink/admin.sock)
Permissions: ping status unlock power media clipboard notifications files files:write commands shell
`

func socketPath() string {
	if d := os.Getenv("LAPTOPLINK_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "admin.sock")
	}
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = filepath.Join(os.TempDir(), fmt.Sprintf("laptoplink-%d", os.Getuid()))
	}
	return filepath.Join(base, "laptoplink", "admin.sock")
}

type client struct{ http *http.Client }

func newClient(sock string) *client {
	return &client{http: &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}}
}

func (c *client) do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://agent"+path, body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the agent (%w); is it running? try: systemctl --user status laptoplink-agent", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("agent returned %s", resp.Status)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "agentctl:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	global := flag.NewFlagSet("agentctl", flag.ContinueOnError)
	global.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	sock := global.String("socket", socketPath(), "admin socket")
	if err := global.Parse(args); err != nil {
		return err
	}
	rest := global.Args()
	if len(rest) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("missing command")
	}
	c := newClient(*sock)
	switch rest[0] {
	case "pair":
		return cmdPair(c, rest[1:])
	case "devices":
		return cmdDevices(c, rest[1:])
	case "unlock":
		return cmdUnlock(c, rest[1:])
	case "status":
		return cmdStatus(c)
	case "remote":
		return cmdRemote(rest[1:])
	case "send":
		return cmdSend(c, rest[1:])
	case "logs":
		return cmdLogs(rest[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", rest[0])
}

func cmdPair(c *client, args []string) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	name := fs.String("name", "", "device label, for example \"My phone\"")
	perms := fs.String("perms", "", "comma separated permissions (default: the agent's default_permissions)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*name) == "" {
		return errors.New("--name is required")
	}
	var pl []string
	if *perms != "" {
		pl = strings.Split(*perms, ",")
	}
	var r struct {
		Payload       string   `json:"payload"`
		ExpiresUnix   int64    `json:"expires_unix"`
		CAFingerprint string   `json:"ca_fingerprint"`
		Host          string   `json:"host"`
		Port          int      `json:"port"`
		Permissions   []string `json:"permissions"`
	}
	if err := c.do("POST", "/v1/pair", map[string]any{"name": *name, "perms": pl}, &r); err != nil {
		return err
	}
	q, err := qrcode.New(r.Payload, qrcode.Medium)
	if err != nil {
		return err
	}
	fmt.Println(q.ToSmallString(false))
	fmt.Printf("Scan this with the laptoplink app. Valid until %s (2 minutes, single use).\n", time.Unix(r.ExpiresUnix, 0).Format("15:04:05"))
	fmt.Printf("Agent:        %s:%d\nCA SHA-256:   %s\nPermissions:  %s\n", r.Host, r.Port, r.CAFingerprint, strings.Join(r.Permissions, ", "))
	fmt.Printf("\nPayload (if the QR cannot be scanned):\n%s\n", r.Payload)
	return nil
}

type device struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	Created     int64    `json:"created_at"`
	LastSeen    int64    `json:"last_seen_at"`
	Revoked     int64    `json:"revoked_at"`
	Connected   bool     `json:"connected"`
}

func ts(u int64) string {
	if u == 0 {
		return "-"
	}
	return time.Unix(u, 0).Format("2006-01-02 15:04")
}

func cmdDevices(c *client, args []string) error {
	if len(args) == 0 {
		return errors.New("devices needs list, revoke or perms")
	}
	switch args[0] {
	case "list":
		var ds []device
		if err := c.do("GET", "/v1/devices", nil, &ds); err != nil {
			return err
		}
		if len(ds) == 0 {
			fmt.Println("no devices paired; run: agentctl pair --name \"My phone\"")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 8, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tSTATE\tLAST SEEN\tPERMISSIONS")
		for _, d := range ds {
			state := "offline"
			switch {
			case d.Revoked != 0:
				state = "revoked"
			case d.Connected:
				state = "online"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, state, ts(d.LastSeen), strings.Join(d.Permissions, ","))
		}
		return w.Flush()
	case "revoke":
		if len(args) != 2 {
			return errors.New("usage: agentctl devices revoke ID")
		}
		var r struct {
			ID, Name string
			Closed   int `json:"connections_closed"`
		}
		if err := c.do("POST", "/v1/devices/"+args[1]+"/revoke", nil, &r); err != nil {
			return err
		}
		fmt.Printf("revoked %s (%s); %d open connection(s) closed\n", r.ID, r.Name, r.Closed)
		fmt.Println("If the phone is lost, also remove it in the Tailscale admin console.")
		return nil
	case "perms":
		if len(args) != 3 {
			return errors.New("usage: agentctl devices perms ID a,b,c")
		}
		var r struct{ Permissions []string }
		if err := c.do("POST", "/v1/devices/"+args[1]+"/perms", map[string]any{"permissions": strings.Split(args[2], ",")}, &r); err != nil {
			return err
		}
		fmt.Println("permissions now:", strings.Join(r.Permissions, ", "))
		return nil
	}
	return fmt.Errorf("unknown devices command %q", args[0])
}

func cmdUnlock(c *client, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: agentctl unlock status|enable|disable")
	}
	var st struct {
		Enabled     bool `json:"enabled"`
		Subscribers int  `json:"subscribers"`
	}
	switch args[0] {
	case "status":
		if err := c.do("GET", "/v1/unlock", nil, &st); err != nil {
			return err
		}
	case "enable", "disable":
		if err := c.do("POST", "/v1/unlock", map[string]any{"enabled": args[0] == "enable"}, &st); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown unlock command %q", args[0])
	}
	fmt.Printf("fingerprint unlock: %s (%d phone(s) listening)\n", map[bool]string{true: "enabled", false: "disabled"}[st.Enabled], st.Subscribers)
	return nil
}

// cmdSend queues a link or a file for the phone.
func cmdSend(c *client, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: agentctl send <https-link|file>")
	}
	body := map[string]string{}
	if strings.HasPrefix(args[0], "http://") || strings.HasPrefix(args[0], "https://") {
		body["url"] = args[0]
	} else {
		abs, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		body["path"] = abs
	}
	var out map[string]string
	if err := c.do("POST", "/v1/send", body, &out); err != nil {
		return err
	}
	fmt.Println("queued for the phone:", out["queued"])
	return nil
}

func cmdStatus(c *client) error {
	var s struct {
		Version, Host, Listen string
		CA                    string `json:"ca_fingerprint"`
		Devices, Connected    int
		Unlock                bool `json:"unlock_enabled"`
	}
	if err := c.do("GET", "/v1/status", nil, &s); err != nil {
		return err
	}
	fmt.Printf("agentd %s\nname:     %s\nlistens:  %s\nCA:       %s\ndevices:  %d paired, %d online\nunlock:   %v\n", s.Version, s.Host, s.Listen, s.CA, s.Devices, s.Connected, s.Unlock)
	return nil
}

func cmdLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	follow := fs.Bool("f", false, "follow")
	n := fs.Int("n", 100, "number of lines")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a := []string{"--user", "-u", "laptoplink-agent", "-o", "cat", "-n", fmt.Sprint(*n)}
	if *follow {
		a = append(a, "-f")
	}
	cmd := exec.Command("journalctl", a...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func dataDir() string {
	if d := os.Getenv("LAPTOPLINK_DATA_DIR"); d != "" {
		return d
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "laptoplink")
}

func randomPassword(n int) (string, error) {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	out := make([]byte, n)
	for i := range out {
		x, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		out[i] = alphabet[x.Int64()]
	}
	return string(out), nil
}

// cmdRemote prepares gnome-remote-desktop's VNC server and stores its password where the agent reads it.
// The phone never types this password: the agent hands it over after a fingerprint.
func cmdRemote(args []string) error {
	if len(args) != 1 || (args[0] != "setup" && args[0] != "status") {
		return errors.New("usage: agentctl remote setup|status")
	}
	file := filepath.Join(dataDir(), "vnc.pass")
	if args[0] == "status" {
		_, err := os.Stat(file)
		fmt.Printf("password file: %s (%s)\n", file, map[bool]string{true: "present", false: "missing, run `agentctl remote setup`"}[err == nil])
		conn, err := net.DialTimeout("tcp", "127.0.0.1:5900", 2*time.Second)
		if err != nil {
			fmt.Println("VNC server on 127.0.0.1:5900: not reachable (log in to GNOME and run `agentctl remote setup`)")
			return nil
		}
		conn.Close()
		fmt.Println("VNC server on 127.0.0.1:5900: reachable")
		return nil
	}
	if _, err := exec.LookPath("grdctl"); err != nil {
		return errors.New("grdctl not found: install gnome-remote-desktop")
	}
	pw, err := randomPassword(8) // classic VNC authentication uses at most 8 characters
	if err != nil {
		return err
	}
	steps := [][]string{
		{"vnc", "enable"},
		{"vnc", "set-auth-method", "password"},
		{"vnc", "set-password", pw}, // grdctl only takes it as an argument: briefly visible to local users
		{"vnc", "disable-view-only"},
	}
	for _, s := range steps {
		if out, err := exec.Command("grdctl", s...).CombinedOutput(); err != nil {
			fmt.Printf("grdctl %s %s: %v %s\n", s[0], s[1], err, strings.TrimSpace(string(out)))
		}
	}
	// The agent switches VNC on only while the phone has the screen open.
	exec.Command("grdctl", "vnc", "disable").Run()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(pw+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Println("remote desktop prepared; password saved to", file, "(VNC stays off until you open the screen in the app)")
	fmt.Println("next: grant the phone the remote permission, e.g. agentctl devices perms ID ping,status,unlock,power,media,clipboard,notifications,files,remote,shell")
	fmt.Println("also load the firewall rules (deploy/nftables/laptoplink.nft) so port 5900 is not open on your LAN")
	return nil
}
