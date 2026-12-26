// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package relay

import (
	"net"
	"net/netip"
	"testing"

	"github.com/AFK-in-RL/tsubasa/link"
	"time"
)

// Use an explicit IPv6 loopback address so the serving endpoint and the
// advertised places agree on the address, independent of IPv4 mapping.
func portHopServer() *net.UDPAddr {
	return net.UDPAddrFromAddrPort(netip.MustParseAddrPort("[::1]:15300"))
}

func portHopPlace(server *net.UDPAddr, port uint16) netip.AddrPort {
	return netip.AddrPortFrom(server.AddrPort().Addr(), port)
}

// Record dial decisions without performing network I/O. An attempt with
// port zero is still an attempt, not a skipped hop.
func portHopAttempts(c *Client, changePort bool) []uint16 {
	var ports []uint16
	c.runUsedHop(changePort, func(port uint16) {
		ports = append(ports, port)
	})
	return ports
}

func TestPortHopRange(t *testing.T) {
	for _, tc := range []struct {
		s        string
		lo, size int
	}{
		{"1-2", 1, 2},
		{"1-65", 1, 65},
		{"1-65535", 1, 65535},
		{"0009-0011", 9, 3},
		{"30000-50000", 30000, 20001},
		{"65472-65535", 65472, 64},
	} {
		ports, err := parsePortRange(tc.s)
		if err != nil || len(ports) != tc.size {
			t.Fatalf("%q: len=%d, want %d; err=%v", tc.s, len(ports), tc.size, err)
		}
		for i, port := range ports {
			if int(port) != tc.lo+i {
				t.Fatalf("%q: port[%d]=%d, want %d", tc.s, i, port, tc.lo+i)
			}
		}
	}
	for _, s := range []string{
		"", "-", "1", "1-", "-2", "0-1", "2-1", "2-2",
		"65535-65536", "1-2-3", " 1-2", "1-2 ", "+1-2",
		"0x10-20", "1-+2", "1_0-20", "１-２",
	} {
		if _, err := parsePortRange(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestPortHopCursor(t *testing.T) {
	server := portHopServer()
	c := &Client{
		cfg:   Config{PortRange: "15300-15302"},
		began: server.AddrPort(),
	}
	check := func(after, retry, want uint16) {
		t.Helper()
		if got := c.nextHopLocked(server, after, retry); got != want {
			t.Fatalf("began=%v after=%d retry=%d: got %d, want %d",
				c.began, after, retry, got, want)
		}
	}

	c.learnPorts(server, []uint16{80, 81})
	check(c.began.Port(), 0, 0)
	if got := c.dialAddr(server).Port; got != 15300 {
		t.Fatalf("range alone changed dial port to %d", got)
	}

	c.cfg.PortHop = 30 * time.Second
	check(c.began.Port(), 0, 15301)
	c.learnPorts(server, nil)
	check(c.began.Port(), 0, 15301)
	c.began = portHopPlace(server, 15302)
	check(c.began.Port(), 0, 15300)
	c.began = portHopPlace(server, 9000)
	check(c.began.Port(), 0, 15300)

	c.cfg.PortRange = ""
	check(c.began.Port(), 0, 0)
	c.learnPorts(server, []uint16{100, 101})
	check(c.began.Port(), 0, 100)
	c.learnPorts(server, []uint16{100, 100})
	check(c.began.Port(), 0, 0)
	c.learnPorts(server, []uint16{0, 101})
	check(c.began.Port(), 0, 0)

	oversized := make([]uint16, 65)
	for i := range oversized {
		oversized[i] = uint16(i + 1)
	}
	c.learnPorts(server, oversized)
	check(c.began.Port(), 0, 0)
}

func TestPortHopLargeRangeCursor(t *testing.T) {
	server := portHopServer()
	c := &Client{cfg: Config{
		PortHop:   30 * time.Second,
		PortRange: "30000-50000",
	}}
	c.learnPorts(server, []uint16{80, 81})
	for _, tc := range []struct {
		began, after, retry, want uint16
	}{
		{15300, 15300, 0, 30000},
		{30000, 30000, 0, 30001},
		{49999, 50000, 0, 30000},
		{30000, 50000, 0, 30001},
		{30000, 50000, 49998, 49998},
		{30000, 50000, 30000, 30001},
	} {
		c.began = portHopPlace(server, tc.began)
		if got := c.nextHopLocked(server, tc.after, tc.retry); got != tc.want {
			t.Errorf("began=%v after=%d retry=%d: got %d, want %d",
				c.began, tc.after, tc.retry, got, tc.want)
		}
	}
}

func TestPortHopFailureSequence(t *testing.T) {
	server := portHopServer()
	c := &Client{
		cfg:   Config{PortHop: 30 * time.Second},
		began: server.AddrPort(),
	}
	c.learnPorts(server, []uint16{15300, 15301, 15302})
	for i, want := range []uint16{15301, 15302, 15301, 15302} {
		tried := c.nextHopLocked(server, c.began.Port(), c.hopRetry)
		if tried != want {
			t.Fatalf("attempt %d: got %d, want %d", i, tried, want)
		}
		c.hopRetry = c.nextHopLocked(server, tried, 0)
		c.dialOn(server, portHopPlace(server, 15300))
		if c.began != server.AddrPort() || c.dialAddr(server).Port != 15300 {
			t.Fatal("timed failure changed serving or ordinary port")
		}
	}
}

func portHopGuardClient(lastHS, lastTX time.Time) (*Client, *net.UDPAddr) {
	server := portHopServer()
	c := &Client{
		servers:  []*net.UDPAddr{server},
		cfg:      Config{PortHop: 30 * time.Second},
		began:    server.AddrPort(),
		lastHS:   lastHS,
		lastTX:   lastTX,
		hopRetry: 15302,
		link:     &link.Link{},
	}
	c.learnPorts(server, []uint16{15300, 15301, 15302, 15303})
	c.dialOn(server, portHopPlace(server, 15303))
	return c, server
}

func TestPortHopFreshSkip(t *testing.T) {
	now := time.Now()
	for _, changePort := range []bool{true, false} {
		c, server := portHopGuardClient(now, now.Add(time.Nanosecond))
		if got := portHopAttempts(c, changePort); len(got) != 0 {
			t.Fatalf("fresh changePort=%t: unexpected attempts %v", changePort, got)
		}
		if c.hopRetry != 15302 || c.dialAddr(server).Port != 15303 || c.began != server.AddrPort() {
			t.Fatalf("fresh changePort=%t: guard changed dialing state", changePort)
		}
	}
}

func TestPortHopIdle(t *testing.T) {
	hs := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name string
		tx   time.Time
	}{
		{"zero", time.Time{}},
		{"before", hs.Add(-time.Nanosecond)},
		{"equal", hs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, server := portHopGuardClient(hs, tc.tx)

			// Ordinary Hop still requires use after the last handshake.
			if got := portHopAttempts(c, false); len(got) != 0 {
				t.Fatalf("idle ordinary Hop: unexpected attempts %v", got)
			}
			if c.hopRetry != 15302 || c.dialAddr(server).Port != 15303 || c.began != server.AddrPort() {
				t.Fatal("idle ordinary Hop changed dialing state")
			}

			// Timed PortHop must dial even without use, honoring the
			// retry cursor rather than staying on the serving port.
			if got := portHopAttempts(c, true); len(got) != 1 || got[0] != 15302 {
				t.Fatalf("idle timed PortHop: got attempts %v, want [15302]", got)
			}
		})
	}
}

func TestPortHopOrdinaryUsed(t *testing.T) {
	hs := time.Now().Add(-time.Hour)
	c, _ := portHopGuardClient(hs, hs.Add(time.Nanosecond))
	if got := portHopAttempts(c, false); len(got) != 1 {
		t.Fatalf("used ordinary Hop: got attempts %v, want one dial", got)
	}
}
