// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package relay

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/internal/fec"
	"github.com/AFK-in-RL/tsubasa/internal/frame"
	"github.com/AFK-in-RL/tsubasa/sizing"
)

// parsePortRange expands an inclusive decimal range. Work in int until both
// the endpoints and the length have been checked (the last port can be 65535).
func parsePortRange(s string) ([]uint16, error) {
	first, last, ok := strings.Cut(s, "-")
	endpoint := func(s string) int {
		if s == "" {
			return 0
		}
		for i := range s {
			if s[i] < '0' || s[i] > '9' {
				return 0
			}
		}
		n, err := strconv.ParseUint(s, 10, 16)
		if err != nil {
			return 0
		}
		return int(n)
	}
	lo, hi := endpoint(first), endpoint(last)
	if !ok || lo == 0 || hi <= lo || hi-lo+1 > 64 {
		return nil, fmt.Errorf("relay config: invalid port range %q (want FIRST-LAST, 2..64 ports within 1..65535)", s)
	}
	ports := make([]uint16, hi-lo+1)
	for i := range ports {
		ports[i] = uint16(lo + i)
	}
	return ports, nil
}

// Validate checks the effective sizing budget before a command touches sockets,
// TUN devices, or host routes. It mirrors the setup mutations applied to Link:
// transport framing first, then FEC repair headroom, then outer obfuscation.
func (c Config) Validate() error {
	// A server may hold only its peers' keys; everything else needs the shared one.
	if len(c.PSK) != crypto.PSKSize && !(len(c.PSK) == 0 && len(c.Peers) > 0) {
		return fmt.Errorf("relay config: PSK must be %d bytes, got %d", crypto.PSKSize, len(c.PSK))
	}
	if err := c.validatePeers(); err != nil {
		return err
	}
	switch c.Transport {
	case "", "udp", "faketcp", "auto":
	default:
		return fmt.Errorf("relay config: invalid transport %q", c.Transport)
	}
	if c.PortHop != 0 && c.PortHop < 5*time.Second {
		return fmt.Errorf("relay config: port hop must be zero or at least 5s")
	}
	if c.PortHop != 0 && c.Transport == "faketcp" {
		return fmt.Errorf("relay config: port hop needs UDP, not faketcp")
	}
	if c.PortRange != "" {
		if _, err := parsePortRange(c.PortRange); err != nil {
			return err
		}
	}
	if c.Idle < 0 || c.Report < 0 || c.Autotune < 0 || c.ReorderHold < 0 {
		return fmt.Errorf("relay config: durations must not be negative")
	}
	if c.Workers < 0 || c.Workers > 1024 {
		return fmt.Errorf("relay config: workers %d out of range 0..1024", c.Workers)
	}
	if c.ReorderDepth < 0 || c.ReorderDepth > 1<<16 {
		return fmt.Errorf("relay config: reorder depth %d out of range 0..65536", c.ReorderDepth)
	}
	if c.Paths < 0 || c.Paths > crypto.MaxPaths {
		return fmt.Errorf("relay config: paths %d out of range 1..%d", c.Paths, crypto.MaxPaths)
	}
	if c.Paths > 1 && c.Transport != "" && c.Transport != "udp" {
		return fmt.Errorf("relay config: several paths need the UDP transport, not %q", c.Transport)
	}
	if c.ObfsPrefix != "" && c.ObfsPrefix != "none" && c.ObfsPrefix != "tls" {
		return fmt.Errorf("relay config: invalid obfs prefix %q", c.ObfsPrefix)
	}
	switch c.Look {
	case "":
		if c.LookName != "" || c.LookTarget != "" {
			return fmt.Errorf("relay config: a look's name or target without the look")
		}
	case "quic":
		if c.Obfs {
			return fmt.Errorf("relay config: the QUIC look takes the obfuscation's place; set one of them")
		}
		// Under TCP headers (faketcp, or auto when it has changed to them) the
		// look takes the form a TCP flow opens with, a TLS handshake.
	case "tls":
		// Over a stream (TCP) either look is the TLS one. Named alone it is for an
		// end that runs streams only: a datagram end refuses it when it starts.
		if c.Obfs {
			return fmt.Errorf("relay config: the TLS look takes the obfuscation's place; set one of them")
		}
	default:
		return fmt.Errorf("relay config: invalid look %q", c.Look)
	}
	if err := c.FEC.validate(); err != nil {
		return err
	}
	if c.Transport == "auto" {
		udp := c
		udp.Transport = "udp"
		if err := udp.validateLinkBudget(); err != nil {
			return err
		}
		ftcp := c
		ftcp.Transport = "faketcp"
		if err := ftcp.validateLinkBudget(); err != nil {
			return fmt.Errorf("relay config auto/faketcp: %w", err)
		}
		return nil
	}
	return c.validateLinkBudget()
}

func (f FECConfig) validate() error {
	if f.MaxGen < 0 || f.MaxGen > fec.MaxGenK {
		return fmt.Errorf("relay config: FEC generation %d out of range 0..%d", f.MaxGen, fec.MaxGenK)
	}
	maxGen := f.maxGen()
	if f.MinRedundancy < 0 || f.MinRedundancy > maxGen {
		return fmt.Errorf("relay config: FEC minimum redundancy %d out of range 0..%d", f.MinRedundancy, maxGen)
	}
	if f.MaxRedundancy < 0 || f.MaxRedundancy > maxGen {
		return fmt.Errorf("relay config: FEC maximum redundancy %d out of range 0..%d", f.MaxRedundancy, maxGen)
	}
	if f.MinRedundancy > 0 && f.MaxRedundancy > 0 && f.MinRedundancy > f.MaxRedundancy {
		return fmt.Errorf("relay config: FEC minimum redundancy exceeds maximum")
	}
	if f.FlushInterval < 0 || f.AdaptInterval < 0 {
		return fmt.Errorf("relay config: FEC intervals must not be negative")
	}
	if math.IsNaN(f.ResidualTarget) || f.ResidualTarget < 0 || f.ResidualTarget >= 1 {
		return fmt.Errorf("relay config: FEC residual target %v out of range [0, 1)", f.ResidualTarget)
	}
	return nil
}

func (c Config) validateLinkBudget() error {
	cfg := c.linkConfig()
	maxWire := cfg.MaxWire
	overhead := crypto.Overhead
	if cfg.FEC.Enabled {
		overhead += frame.FecDataHdr
		maxWire -= (frame.FecRepairHdr - frame.FecDataHdr) + fec.SymOverhead
	}
	overhead += cfg.obfsOverhead()
	p := sizing.Params{
		Overhead: overhead,
		DataHdr:  frame.DataHdr,
		FragHdr:  frame.FragHdr,
		MaxWire:  maxWire,
		Win:      cfg.Win,
		Policy:   cfg.Policy,
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("relay config: %w", err)
	}
	return nil
}
