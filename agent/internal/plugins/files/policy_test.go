package files

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Sameal11/laptoplink/agent/internal/config"
)

func setup(t *testing.T) (*Policy, string) {
	root := t.TempDir()
	for _, d := range []string{"share", "private", "share/sub", "secret", "outside"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "share/a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(root, "outside/o.txt"), []byte("o"), 0o644)
	os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "share/escape"))
	os.Symlink(filepath.Join(root, "secret"), filepath.Join(root, "share/tosecret"))
	p := NewPolicy(config.FilesConfig{
		Allow:     []string{filepath.Join(root, "share")},
		Sensitive: []string{filepath.Join(root, "private")},
		Deny:      []string{filepath.Join(root, "secret"), filepath.Join(root, "share/sub")},
		MaxFileMB: 1, ReadOnly: true,
	})
	return p, root
}

func TestCheck(t *testing.T) {
	p, root := setup(t)
	j := func(s string) string { return filepath.Join(root, s) }
	cases := []struct {
		path     string
		ok, sens bool
	}{
		{j("share/a.txt"), true, false},
		{j("share"), true, false},
		{j("private/x"), true, true},
		{j("share/../outside/o.txt"), false, false}, // .. escape
		{j("share/escape/o.txt"), false, false},     // symlink escape
		{j("share/tosecret"), false, false},         // symlink into deny
		{j("share/sub/file"), false, false},         // deny inside allow
		{j("share/new-file.txt"), true, false},      // nonexistent file in allowed dir
		{j("share/escape/new.txt"), false, false},   // nonexistent via symlink
		{j("outside/o.txt"), false, false},
		{"relative/path", false, false},
		{"", false, false},
		{j("share") + "x", false, false}, // prefix lookalike
	}
	for _, c := range cases {
		_, sens, err := p.Check(c.path)
		if (err == nil) != c.ok || (err == nil && sens != c.sens) {
			t.Errorf("Check(%q) = sens %v err %v; want ok=%v sens=%v", c.path, sens, err, c.ok, c.sens)
		}
	}
}
