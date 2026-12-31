package lan

import (
	"errors"
	"net"
	"testing"
)

func addrs(t *testing.T, cidrs ...string) []net.Addr {
	t.Helper()
	var out []net.Addr
	for _, c := range cidrs {
		ip, n, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
	}
	return out
}

func TestTheHousesAddressIsTaken(t *testing.T) {
	// en0 as it can look while DHCP takes over from macOS's own address.
	got, err := reachable(addrs(t, "fe80::1/64", "169.254.21.144/16", "10.25.113.151/24"))
	if err != nil || got.String() != "10.25.113.151" {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestAnAddressMacOSGaveItselfIsNone(t *testing.T) {
	for _, on := range [][]string{{"169.254.21.144/16"}, {"fe80::1/64"}, {}} {
		if got, err := reachable(addrs(t, on...)); !errors.Is(err, ErrNoAddress) {
			t.Errorf("%v: got %v %v, want ErrNoAddress", on, got, err)
		}
	}
}

func TestAnAddressSetByHandWins(t *testing.T) {
	if got, err := MediaBase("http://mac.lan:8180/")(); err != nil || got != "http://mac.lan:8180" {
		t.Fatalf("got %q %v", got, err)
	}
}
