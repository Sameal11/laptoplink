package status

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	root := t.TempDir()
	w := func(p, c string) {
		os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755)
		os.WriteFile(filepath.Join(root, p), []byte(c), 0o644)
	}
	w("proc/loadavg", "0.50 1.25 2.00 1/100 123\n")
	w("proc/uptime", "3600.55 100.0\n")
	w("proc/meminfo", "MemTotal:       16000000 kB\nMemFree: 1 kB\nMemAvailable:    8000000 kB\n")
	w("sys/class/power_supply/BAT0/capacity", "87\n")
	w("sys/class/power_supply/BAT0/status", "Charging\n")
	r := Read(root)
	if r.Load5 != 1.25 || r.UptimeSeconds != 3600 || r.MemTotalKb != 16000000 || r.MemAvailableKb != 8000000 || r.BatteryPercent != 87 || !r.Charging {
		t.Fatalf("%+v", r)
	}
	if Read(t.TempDir()).BatteryPercent != -1 {
		t.Fatal("no battery should be -1")
	}
}
