package inbox

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Sameal11/laptoplink/agent/internal/audit"
	"github.com/Sameal11/laptoplink/agent/internal/config"
)

func TestValidateURL(t *testing.T) {
	for _, bad := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "http://", "ftp://x/y", "https://a\nb"} {
		if _, err := ValidateURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if u, err := ValidateURL(" https://example.com/a?b=1 "); err != nil || u != "https://example.com/a?b=1" {
		t.Errorf("got %q %v", u, err)
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{"a.txt": "a.txt", "../../etc/passwd": "passwd", "/x/y.jpg": "y.jpg", ".bashrc": "bashrc", "C:\\u\\p.png": "p.png"}
	for in, want := range cases {
		got, err := SafeName(in)
		if err != nil || got != want {
			t.Errorf("%q -> %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "..", "/", "...", " "} {
		if _, err := SafeName(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestUniquePathAndPush(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), nil, 0o600)
	if got := UniquePath(dir, "a.txt"); filepath.Base(got) != "a (1).txt" {
		t.Errorf("got %s", got)
	}
	p := New(config.InboxConfig{Dir: dir}, 1, audit.Nop{})
	if _, err := p.PushFile("rel.txt"); err == nil {
		t.Error("relative path accepted")
	}
	if _, err := p.PushFile(dir); err == nil {
		t.Error("directory accepted")
	}
	id, err := p.PushFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if it, ok := p.find(id); !ok || it.pb.Name != "a.txt" {
		t.Error("item not found")
	}
	if err := p.PushLink("file:///etc/passwd"); err == nil {
		t.Error("bad link queued")
	}
}
