// Package config loads the agent's TOML config and resolves its directories.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Agent    AgentConfig     `toml:"agent"`
	Unlock   UnlockConfig    `toml:"unlock"`
	Files    FilesConfig     `toml:"files"`
	Inbox    InboxConfig     `toml:"inbox"`
	Remote   RemoteConfig    `toml:"remote"`
	UI       UIConfig        `toml:"ui"`
	Commands []CommandConfig `toml:"commands"`

	Paths Paths `toml:"-"`
}

type AgentConfig struct {
	Port               int      `toml:"port"`
	Listen             string   `toml:"listen"`    // host or IP; empty means the Tailscale interface address
	Interface          string   `toml:"interface"` // default tailscale0
	Hostname           string   `toml:"hostname"`  // name in certificates and the QR code
	ExtraSANs          []string `toml:"extra_sans"`
	DefaultPermissions []string `toml:"default_permissions"`
}

type UnlockConfig struct {
	Enabled        bool `toml:"enabled"`
	TimeoutSeconds int  `toml:"timeout_seconds"`
}

type FilesConfig struct {
	Allow     []string `toml:"allow"`
	Sensitive []string `toml:"sensitive"`
	Deny      []string `toml:"deny"`
	ReadOnly  bool     `toml:"read_only"`
	MaxFileMB int      `toml:"max_file_mb"`
	// Approval says when browsing and downloading from allowed folders needs a fingerprint:
	// "locked" (default): only while the screen is locked; "always": every time; "never": never.
	// Sensitive folders and uploads always need one.
	Approval string `toml:"approval"`
	// ApprovalMinutes: after one fingerprint, the same phone can browse allowed folders for this long
	// without asking again (sensitive folders always ask). 0 = ask every time.
	ApprovalMinutes int `toml:"approval_minutes"`
}

// UIConfig controls the laptop Control Center (a web page on the loopback address only).
type UIConfig struct {
	Enabled bool   `toml:"enabled"`
	Addr    string `toml:"addr"`   // must be a loopback address, default 127.0.0.1:7444
	Notify  bool   `toml:"notify"` // desktop notification when a file or link arrives from the phone
}

// RemoteConfig controls the in-app desktop and terminal.
type RemoteConfig struct {
	VNCAddr string `toml:"vnc_addr"` // the local VNC server (gnome-remote-desktop), default 127.0.0.1:5900
	Shell   string `toml:"shell"`    // empty = $SHELL or /bin/bash
	// ManageVNC (default true): the agent turns the VNC server on only while a desktop session is open
	// and off again afterwards, so port 5900 is closed the rest of the time.
	ManageVNC bool `toml:"manage_vnc"`
}

// InboxConfig controls link and file transfer.
type InboxConfig struct {
	Dir       string `toml:"dir"`        // received files go here (and only here)
	OpenLinks bool   `toml:"open_links"` // open received links with xdg-open
	// RequireApproval: ask for a fingerprint for every file sent from the phone (default false;
	// files can only land in Dir and are limited by files.max_file_mb).
	RequireApproval bool `toml:"require_approval"`
}

type CommandConfig struct {
	Name           string   `toml:"name"`
	Description    string   `toml:"description"`
	Exec           []string `toml:"exec"`
	Safe           bool     `toml:"safe"`
	TimeoutSeconds int      `toml:"timeout_seconds"`
}

// Paths are the directories the agent uses.
type Paths struct {
	ConfigFile string
	DataDir    string
	RuntimeDir string
}

func (p Paths) PamSocket() string    { return filepath.Join(p.RuntimeDir, "pam.sock") }
func (p Paths) AdminSocket() string  { return filepath.Join(p.RuntimeDir, "admin.sock") }
func (p Paths) RegistryFile() string { return filepath.Join(p.DataDir, "registry.db") }

var DefaultPermissions = []string{"ping", "status", "unlock", "power", "media", "clipboard", "notifications", "files"}

// ResolvePaths applies XDG defaults and the LAPTOPLINK_* overrides used by tests.
func ResolvePaths() Paths {
	home, _ := os.UserHomeDir()
	cfg := os.Getenv("LAPTOPLINK_CONFIG")
	if cfg == "" {
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
		cfg = filepath.Join(base, "laptoplink", "config.toml")
	}
	data := os.Getenv("LAPTOPLINK_DATA_DIR")
	if data == "" {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		data = filepath.Join(base, "laptoplink")
	}
	run := os.Getenv("LAPTOPLINK_RUNTIME_DIR")
	if run == "" {
		base := os.Getenv("XDG_RUNTIME_DIR")
		if base == "" {
			base = filepath.Join(os.TempDir(), fmt.Sprintf("laptoplink-%d", os.Getuid()))
		}
		run = filepath.Join(base, "laptoplink")
	}
	return Paths{ConfigFile: cfg, DataDir: data, RuntimeDir: run}
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Agent:  AgentConfig{Port: 7443, Interface: "tailscale0", DefaultPermissions: append([]string(nil), DefaultPermissions...)},
		Unlock: UnlockConfig{Enabled: true, TimeoutSeconds: 10},
		Files: FilesConfig{
			Allow:           []string{"~/Desktop", "~/Documents", "~/Downloads", "~/Music", "~/Pictures", "~/Sync"},
			Sensitive:       []string{"~/Documents/Private"},
			Deny:            []string{"~/.ssh", "~/.gnupg", "~/.config", "~/.local/share/laptoplink"},
			ReadOnly:        true,
			MaxFileMB:       512,
			Approval:        "locked",
			ApprovalMinutes: 10,
		},
		UI:     UIConfig{Enabled: true, Addr: "127.0.0.1:7444", Notify: true},
		Remote: RemoteConfig{VNCAddr: "127.0.0.1:5900", ManageVNC: true},
		Inbox:  InboxConfig{Dir: "~/Downloads/LaptopLink", OpenLinks: true},
	}
}

// Load reads the config file if it exists; a missing file means defaults.
func Load(paths Paths) (*Config, error) {
	c := Default()
	c.Paths = paths
	data, err := os.ReadFile(paths.ConfigFile)
	switch {
	case err == nil:
		if _, err := toml.Decode(string(data), &c); err != nil {
			return nil, fmt.Errorf("parse %s: %w", paths.ConfigFile, err)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, err
	}
	c.Paths = paths
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) Validate() error {
	if c.Agent.Port < 1 || c.Agent.Port > 65535 {
		return fmt.Errorf("agent.port %d out of range", c.Agent.Port)
	}
	if c.Unlock.TimeoutSeconds < 1 || c.Unlock.TimeoutSeconds > 30 {
		return fmt.Errorf("unlock.timeout_seconds must be 1..30")
	}
	if c.Files.MaxFileMB < 1 {
		return fmt.Errorf("files.max_file_mb must be positive")
	}
	switch c.Files.Approval {
	case "", "locked", "always", "never":
	default:
		return fmt.Errorf("files.approval must be locked, always or never")
	}
	seen := map[string]bool{}
	for _, cmd := range c.Commands {
		if cmd.Name == "" || len(cmd.Exec) == 0 {
			return fmt.Errorf("commands need a name and exec")
		}
		if seen[cmd.Name] {
			return fmt.Errorf("duplicate command %q", cmd.Name)
		}
		seen[cmd.Name] = true
	}
	return nil
}

// Save writes the configuration to its file, keeping the previous file as config.toml.bak.
// Comments in the old file are not preserved.
func (c *Config) Save() error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.Paths.ConfigFile), 0o700); err != nil {
		return err
	}
	if old, err := os.ReadFile(c.Paths.ConfigFile); err == nil {
		os.WriteFile(c.Paths.ConfigFile+".bak", old, 0o600)
	}
	var buf strings.Builder
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return err
	}
	tmp := c.Paths.ConfigFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(buf.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.Paths.ConfigFile)
}

// ExpandHome expands a leading ~ to the user's home directory.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// KnownPermissions lists every permission string the agent understands.
var KnownPermissions = []string{"ping", "status", "unlock", "power", "media", "clipboard", "notifications", "files", "files:write", "commands", "shell", "remote"}

// ValidatePermissions rejects unknown permission names.
func ValidatePermissions(perms []string) error {
	for _, p := range perms {
		ok := false
		for _, k := range KnownPermissions {
			if p == k {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("unknown permission %q", p)
		}
	}
	return nil
}
