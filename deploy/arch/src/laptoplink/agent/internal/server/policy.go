package server

import "strings"

// MethodPolicy says what a call needs. Anything not listed here and not covered by a
// plugin's Permission() is refused.
type MethodPolicy struct {
	Public   bool   // no client certificate needed (Pairing/Pair only)
	Perm     string // permission the device must hold; empty = any paired device
	Approval bool   // needs a fresh fingerprint proof before the handler runs
}

const (
	pairingSvc       = "/laptoplink.v1.Pairing/"
	authSvc          = "/laptoplink.v1.Auth/"
	systemSvc        = "/laptoplink.v1.System/"
	mediaSvc         = "/laptoplink.v1.Media/"
	clipboardSvc     = "/laptoplink.v1.Clipboard/"
	commandsSvc      = "/laptoplink.v1.Commands/"
	notificationsSvc = "/laptoplink.v1.Notifications/"
	filesSvc         = "/laptoplink.v1.Files/"
	remoteSvc        = "/laptoplink.v1.Remote/"
)

// Methods with Approval=false whose handlers ask for approval themselves:
// Files/List and Files/Download (sensitive roots), Files/Upload (always), Commands/Run (unless safe).
var methodPolicy = map[string]MethodPolicy{
	pairingSvc + "Pair":   {Public: true},
	pairingSvc + "Revoke": {},

	authSvc + "Subscribe":     {Perm: "unlock"},
	authSvc + "Respond":       {Perm: "unlock"},
	authSvc + "BeginApproval": {},

	systemSvc + "Ping":     {Perm: "ping"},
	systemSvc + "Status":   {Perm: "status"},
	systemSvc + "Lock":     {Perm: "power"},
	systemSvc + "Unlock":   {Perm: "unlock", Approval: true},
	systemSvc + "Suspend":  {Perm: "power"},
	systemSvc + "Poweroff": {Perm: "power", Approval: true},

	mediaSvc + "GetState":  {Perm: "media"},
	mediaSvc + "Control":   {Perm: "media"},
	mediaSvc + "SetVolume": {Perm: "media"},

	clipboardSvc + "Get": {Perm: "clipboard", Approval: true},
	clipboardSvc + "Set": {Perm: "clipboard"},

	commandsSvc + "List": {Perm: "commands"},
	commandsSvc + "Run":  {Perm: "commands"},

	notificationsSvc + "Subscribe": {Perm: "notifications"},

	remoteSvc + "Desktop": {Perm: "remote", Approval: true},
	remoteSvc + "Shell":   {Perm: "shell", Approval: true},

	filesSvc + "Roots":    {Perm: "files"},
	filesSvc + "List":     {Perm: "files"},
	filesSvc + "Download": {Perm: "files"},
	filesSvc + "Upload":   {Perm: "files"},
}

func serviceOf(fullMethod string) string {
	// "/pkg.Service/Method" -> "pkg.Service"
	m := strings.TrimPrefix(fullMethod, "/")
	if i := strings.Index(m, "/"); i >= 0 {
		return m[:i]
	}
	return m
}

func lookupPolicy(fullMethod string, services map[string]string) (MethodPolicy, bool) {
	if p, ok := methodPolicy[fullMethod]; ok {
		return p, true
	}
	if perm, ok := services[serviceOf(fullMethod)]; ok && perm != "" {
		return MethodPolicy{Perm: perm}, true
	}
	return MethodPolicy{}, false
}
