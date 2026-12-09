package remote

import "testing"

func TestClamp(t *testing.T) {
	if clamp(0, 24, 5, 500) != 24 || clamp(1, 24, 5, 500) != 5 || clamp(9999, 24, 5, 500) != 500 || clamp(40, 24, 5, 500) != 40 {
		t.Fatal("clamp")
	}
}

func TestPTYOpens(t *testing.T) {
	m, s, err := openPTY(24, 80)
	if err != nil {
		t.Skipf("no pty here: %v", err)
	}
	m.Close()
	s.Close()
}
