// Package status reads battery, load and memory figures from /sys and /proc.
package status

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
)

// Read gathers status. root is "" for the real filesystem; tests pass a fake tree.
func Read(root string) *pb.StatusReply {
	r := &pb.StatusReply{BatteryPercent: -1}
	if b, err := os.ReadFile(filepath.Join(root, "/proc/loadavg")); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 3 {
			r.Load1, _ = strconv.ParseFloat(f[0], 64)
			r.Load5, _ = strconv.ParseFloat(f[1], 64)
			r.Load15, _ = strconv.ParseFloat(f[2], 64)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "/proc/uptime")); err == nil {
		if f := strings.Fields(string(b)); len(f) >= 1 {
			u, _ := strconv.ParseFloat(f[0], 64)
			r.UptimeSeconds = int64(u)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "/proc/meminfo")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			v, _ := strconv.ParseInt(f[1], 10, 64)
			switch f[0] {
			case "MemTotal:":
				r.MemTotalKb = v
			case "MemAvailable:":
				r.MemAvailableKb = v
			}
		}
	}
	bats, _ := filepath.Glob(filepath.Join(root, "/sys/class/power_supply/BAT*"))
	for _, bat := range bats {
		if b, err := os.ReadFile(filepath.Join(bat, "capacity")); err == nil {
			if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				r.BatteryPercent = int32(v)
			}
		}
		if b, err := os.ReadFile(filepath.Join(bat, "status")); err == nil {
			s := strings.TrimSpace(string(b))
			r.Charging = s == "Charging" || s == "Full"
		}
		break
	}
	return r
}
