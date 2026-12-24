// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package relay

import (
	"net"
	"testing"
	"time"
)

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
				t.Fatalf("%q: port[%d]=%d", tc.s, i, port)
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
	server := &net.UDPAddr{Port: 15300}
	c := &Client{cfg: Config{PortRange: "15300-15302"}, began: 15300}
	check := func(after, retry, want uint16) {
		t.Helper()
		if got := c.nextHopLocked(server, after, retry); got != want {
			t.Fatalf("began=%d after=%d retry=%d: got %d, want %d", c.began, after, retry, got, want)
		}
	}
	c.learnPorts(server, []uint16{80, 81})
	check(c.began, 0, 0)
	if got := c.dialAddr(server).Port; got != 15300 {
		t.Fatalf("range alone changed dial port to %d", got)
	}
	c.cfg.PortHop = 30 * time.Second
	check(c.began, 0, 15301)
	c.learnPorts(server, nil)
	check(c.began, 0, 15301)
	c.began = 15302
	check(c.began, 0, 15300)
	c.began = 9000
	check(c.began, 0, 15300)

	c.cfg.PortRange = ""
	check(c.began, 0, 0)
	c.learnPorts(server, []uint16{100, 101})
	check(c.began, 0, 100)
	c.learnPorts(server, []uint16{100, 100})
	check(c.began, 0, 0)
	c.learnPorts(server, []uint16{0, 101})
	check(c.began, 0, 0)

	oversized := make([]uint16, 65)
	for i := range oversized {
		oversized[i] = uint16(i + 1)
	}
	c.learnPorts(server, oversized)
	check(c.began, 0, 0)
}

func TestPortHopLargeRangeCursor(t *testing.T) {
	server := &net.UDPAddr{Port: 15300}
	c := &Client{cfg: Config{PortHop: 30 * time.Second, PortRange: "30000-50000"}}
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
		c.began = tc.began
		if got := c.nextHopLocked(server, tc.after, tc.retry); got != tc.want {
			t.Errorf("began=%d after=%d retry=%d: got %d, want %d", tc.began, tc.after, tc.retry, got, tc.want)
		}
	}
}

func TestPortHopFailureSequence(t *testing.T) {
	server := &net.UDPAddr{Port: 15300}
	c := &Client{cfg: Config{PortHop: 30 * time.Second}, began: 15300}
	c.learnPorts(server, []uint16{15300, 15301, 15302})
	for i, want := range []uint16{15301, 15302, 15301, 15302} {
		tried := c.nextHopLocked(server, c.began, c.hopRetry)
		if tried != want {
			t.Fatalf("attempt %d: got %d, want %d", i, tried, want)
		}
		c.hopRetry = c.nextHopLocked(server, tried, 0)
		c.dialOn(server, 15300)
		if c.began != 15300 || c.dialAddr(server).Port != 15300 {
			t.Fatal("timed failure changed serving or ordinary port")
		}
	}
}

func TestPortHopFreshSkip(t *testing.T) {
	server := &net.UDPAddr{Port: 15300}
	now := time.Now()
	c := &Client{
		servers:  []*net.UDPAddr{server},
		cfg:      Config{PortHop: 30 * time.Second},
		began:    15300,
		lastHS:   now,
		lastTX:   now.Add(time.Nanosecond),
		hopRetry: 15302,
	}
	c.learnPorts(server, []uint16{15300, 15301, 15302, 15303})
	c.dialOn(server, 15303)
	for _, changePort := range []bool{true, false} {
		c.usedHop(changePort)
		if c.hopRetry != 15302 || c.dialAddr(server).Port != 15303 || c.began != 15300 {
			t.Fatal("fresh guard changed dialing state")
		}
	}
	c.lastHS = now.Add(-time.Hour)
	c.lastTX = c.lastHS
	c.usedHop(true)
	if c.hopRetry != 15302 || c.dialAddr(server).Port != 15303 {
		t.Fatal("idle guard changed dialing state")
	}
}
