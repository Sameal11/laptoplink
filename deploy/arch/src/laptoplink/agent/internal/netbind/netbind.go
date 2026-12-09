// Package netbind finds the Tailscale address the agent must bind to.
package netbind

import (
	"context"
	"fmt"
	"net"
	"time"
)

// Addrs returns the IP addresses of a network interface.
func Addrs(iface string) ([]net.IP, error) {
	ifc, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, err
	}
	as, err := ifc.Addrs()
	if err != nil {
		return nil, err
	}
	var out []net.IP
	for _, a := range as {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLinkLocalUnicast() {
			out = append(out, ipn.IP)
		}
	}
	return out, nil
}

// First4 returns the first IPv4 address in the list.
func First4(ips []net.IP) net.IP {
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4
		}
	}
	return nil
}

// Wait polls until the interface has an IPv4 address, backing off up to 10 s.
// It returns all interface addresses and the one to bind to.
func Wait(ctx context.Context, iface string, logf func(string, ...any)) ([]net.IP, net.IP, error) {
	delay := time.Second
	for {
		ips, err := Addrs(iface)
		if err == nil {
			if ip := First4(ips); ip != nil {
				return ips, ip, nil
			}
		}
		if logf != nil {
			logf("waiting for interface %s: %v", iface, errOr(err))
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(delay):
		}
		if delay < 10*time.Second {
			delay *= 2
		}
	}
}

func errOr(err error) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("no IPv4 address yet")
}
