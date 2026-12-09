// Package files implements the allowlisted file service.
package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Sameal11/laptoplink/agent/internal/config"
)

var (
	ErrDenied   = errors.New("path is not allowed")
	ErrNotAbs   = errors.New("path must be absolute")
	ErrReadOnly = errors.New("uploads are not allowed")
)

// Policy decides which paths a device may touch. Deny always wins; symlinks and ".."
// are resolved before any comparison so nothing can escape an allowed root.
type Policy struct {
	allow, sensitive, deny []string
	ReadOnly               bool
	Approval               string
	ApprovalTTL            time.Duration
	MaxBytes               int64
}

func NewPolicy(c config.FilesConfig) *Policy {
	return &Policy{
		allow:       resolveRoots(c.Allow),
		sensitive:   resolveRoots(c.Sensitive),
		deny:        resolveRoots(c.Deny),
		ReadOnly:    c.ReadOnly,
		Approval:    c.Approval,
		ApprovalTTL: time.Duration(c.ApprovalMinutes) * time.Minute,
		MaxBytes:    int64(c.MaxFileMB) << 20,
	}
}

func resolveRoots(in []string) []string {
	var out []string
	for _, r := range in {
		r = config.ExpandHome(r)
		if !filepath.IsAbs(r) {
			continue
		}
		out = append(out, resolve(filepath.Clean(r)))
	}
	return out
}

// resolve evaluates symlinks of the longest existing ancestor and re-appends the rest.
func resolve(p string) string {
	rest := ""
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func anyWithin(path string, roots []string) bool {
	for _, r := range roots {
		if within(path, r) {
			return true
		}
	}
	return false
}

// Check returns the resolved path and whether it lies under a sensitive root.
func (p *Policy) Check(path string) (resolved string, sensitive bool, err error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return "", false, ErrDenied
	}
	path = config.ExpandHome(path)
	if !filepath.IsAbs(path) {
		return "", false, ErrNotAbs
	}
	resolved = resolve(filepath.Clean(path))
	if anyWithin(resolved, p.deny) {
		return "", false, ErrDenied
	}
	if anyWithin(resolved, p.sensitive) {
		return resolved, true, nil
	}
	if anyWithin(resolved, p.allow) {
		return resolved, false, nil
	}
	return "", false, ErrDenied
}

// Roots lists the configured roots that are not denied.
func (p *Policy) Roots() (allow, sensitive []string) {
	return p.allow, p.sensitive
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }
