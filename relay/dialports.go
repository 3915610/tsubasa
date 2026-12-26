// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package relay

import (
	"net"
	"net/netip"
	"slices"
)

// A session made on one of a server's ports carries on over the others
// (explore.go), but a port can stop answering while the others go on: a
// censor that judged a flow blocks the client's traffic to that port for
// minutes, or closes the port for good. So the client keeps each server's
// ports and addresses and sends a handshake to the place last found answering:
// at first the one it was given; once the flows to the session's own have
// died, that of a flow that carries the traffic; once a handshake goes
// unanswered, the server's next.
type dialPlan struct {
	places []netip.AddrPort // the server's ports as it gave them, at each of its addresses
	at     netip.AddrPort   // where the next handshake goes; the zero value: where the client was given
}

// dialAddr is where a handshake with server goes.
func (c *Client) dialAddr(server *net.UDPAddr) *net.UDPAddr {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.dial[server.String()]; p != nil && p.at.IsValid() && p.at != placeAt(server) {
		return net.UDPAddrFromAddrPort(p.at)
	}
	return server
}

// tcpAddr is where a flow under TCP headers goes: the further ways to server
// are UDP's.
func (c *Client) tcpAddr(server *net.UDPAddr) *net.UDPAddr {
	if a := c.dialAddr(server); a.IP.Equal(server.IP) {
		return a
	}
	return server
}

// learnPorts takes the ports server said it has.
func (c *Client) learnPorts(server *net.UDPAddr, ports []uint16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.planLocked(server, ports)
}

func (c *Client) planLocked(server *net.UDPAddr, ports []uint16) *dialPlan {
	places := c.cfg.places(server, ports)
	if len(places) < 2 {
		delete(c.dial, server.String())
		return nil
	}
	if c.dial == nil {
		c.dial = make(map[string]*dialPlan)
	}
	p := c.dial[server.String()]
	if p == nil {
		p = &dialPlan{}
		c.dial[server.String()] = p
	}
	p.places = places
	return p
}

// dialFailed moves the next handshake with server on from tried, which did not
// answer, to the server's next place; it says which, the zero value for none.
// A server not heard from yet has the port the client was given, at each of
// its addresses.
func (c *Client) dialFailed(server, tried *net.UDPAddr) netip.AddrPort {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.dial[server.String()]
	if p == nil && len(c.cfg.Also) > 0 {
		p = c.planLocked(server, []uint16{uint16(server.Port)})
	}
	if p == nil || len(p.places) == 0 {
		return netip.AddrPort{}
	}
	i := slices.Index(p.places, placeAt(tried))
	p.at = p.places[(i+1)%len(p.places)]
	return p.at
}

// successor requires a nonempty list. If after is absent, start at the first port.
func successor(ports []uint16, after uint16) uint16 {
	return ports[(slices.Index(ports, after)+1)%len(ports)]
}

// nextHopLocked chooses only a port. A timed hop stays on the serving IP;
// neither its selection nor its failure advances the ordinary dial plan.
func (c *Client) nextHopLocked(server *net.UDPAddr, after, retry uint16) uint16 {
	if c.cfg.PortHop == 0 || !c.began.IsValid() {
		return 0
	}

	var ports []uint16
	if c.cfg.PortRange != "" {
		var err error
		ports, err = parsePortRange(c.cfg.PortRange)
		if err != nil || len(ports) < 2 {
			return 0
		}
	} else {
		p := c.dial[server.String()]
		if p == nil {
			return 0
		}
		for _, at := range p.places {
			if at.Addr() != c.began.Addr() {
				continue
			}
			port := at.Port()
			if port == 0 || slices.Contains(ports, port) || len(ports) == 64 {
				return 0
			}
			ports = append(ports, port)
		}
		if len(ports) < 2 {
			return 0
		}
	}

	serving := c.began.Port()
	if retry != 0 && retry != serving && slices.Contains(ports, retry) {
		return retry
	}
	next := successor(ports, after)
	if next == serving {
		next = successor(ports, next)
	}
	return next
}

// dialOn sends the next handshake with server to at, found answering.
func (c *Client) dialOn(server *net.UDPAddr, at netip.AddrPort) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.dial[server.String()]; p != nil && slices.Contains(p.places, at) {
		p.at = at
	}
}
