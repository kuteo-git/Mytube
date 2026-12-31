// Package lan knows this Mac's address as the speakers reach it.
package lan

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// ErrNoAddress is a Mac the house's network has not given an address.
var ErrNoAddress = errors.New("this Mac has no address on the LAN")

// The interface the phones are set up with.
const device = "en0"

const gatewayPort = "8180"

// MediaBase answers where a speaker fetches from: fixed when that is set, or
// else the gateway at the address this Mac has when asked. Asked at every
// song, because the address is DHCP's: read once at a boot it was the one
// macOS gives itself while DHCP has not answered, and every song cast for
// five hours stayed loading (2026-12-31).
func MediaBase(fixed string) func() (string, error) {
	fixed = strings.TrimRight(fixed, "/")
	return func() (string, error) {
		if fixed != "" {
			return fixed, nil
		}
		iface, err := net.InterfaceByName(device)
		if err != nil {
			return "", fmt.Errorf("%s: %v: %w", device, err, ErrNoAddress)
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return "", fmt.Errorf("%s: %v: %w", device, err, ErrNoAddress)
		}
		ip, err := reachable(addrs)
		if err != nil {
			return "", err
		}
		return "http://" + net.JoinHostPort(ip.String(), gatewayPort), nil
	}
}

// reachable is the first IPv4 address the rest of the house can reach:
// never 169.254.x.x, which is macOS's own.
func reachable(addrs []net.Addr) (net.IP, error) {
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ip := n.IP.To4(); ip != nil && !ip.IsLinkLocalUnicast() && !ip.IsLoopback() {
			return ip, nil
		}
	}
	return nil, ErrNoAddress
}
