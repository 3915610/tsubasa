// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package relay

import (
	"net"
	"os"
	"sync"
	"time"
)

// multiWire is several wires to one server used as one: each is a path of the
// session (link.OpenPaths), on a socket and so a source port of its own. A
// datagram is written to the wire its sealed header names; reads come from all
// of them.
//
// It sits above the obfuscation: what it is given to write is a sealed packet,
// whose header says the path, and each wire under it obfuscates for itself.
type multiWire struct {
	wires []wireConn // by path; [0] is the wire the handshake was made on

	in     chan []byte   // datagrams read, each in a buffer from multiReadPool
	failed chan error    // the first wire's read error: without it there is no session
	closed chan struct{} // closed by Close
	once   sync.Once

	mu       sync.Mutex
	deadline time.Time
}

var multiReadPool = sync.Pool{New: func() any { b := make([]byte, maxDatagram); return &b }}

// newMultiWire takes over the wires. first has made the handshake; the others
// have carried nothing yet.
func newMultiWire(first wireConn, more []wireConn) *multiWire {
	m := &multiWire{
		wires:  append([]wireConn{first}, more...),
		in:     make(chan []byte, 256),
		failed: make(chan error, 1),
		closed: make(chan struct{}),
	}
	for i, w := range m.wires {
		go m.read(i, w)
	}
	return m
}

func (m *multiWire) read(path int, w wireConn) {
	for {
		bp := multiReadPool.Get().(*[]byte)
		n, err := w.Read(*bp)
		if err != nil {
			multiReadPool.Put(bp)
			select {
			case <-m.closed:
				return
			default:
			}
			if path == 0 {
				// The session's first path is where it was made, and where a client
				// learns that its server has gone: its error is the wire's.
				select {
				case m.failed <- err:
				default:
				}
				return
			}
			// Another path's socket refusing is that path failing, which the link
			// sees for itself as reports stop. Not a busy loop on a dead socket.
			select {
			case <-m.closed:
				return
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		select {
		case m.in <- (*bp)[:n]:
		case <-m.closed:
			multiReadPool.Put(bp)
			return
		}
	}
}

func (m *multiWire) Read(p []byte) (int, error) {
	m.mu.Lock()
	deadline := m.deadline
	m.mu.Unlock()
	var timeout <-chan time.Time
	if !deadline.IsZero() {
		d := time.Until(deadline)
		if d <= 0 {
			// Still take a datagram that is already waiting, as a socket would.
			select {
			case b := <-m.in:
				return m.take(p, b), nil
			default:
				return 0, os.ErrDeadlineExceeded
			}
		}
		t := time.NewTimer(d)
		defer t.Stop()
		timeout = t.C
	}
	select {
	case b := <-m.in:
		return m.take(p, b), nil
	case err := <-m.failed:
		return 0, err
	case <-timeout:
		return 0, os.ErrDeadlineExceeded
	case <-m.closed:
		return 0, net.ErrClosed
	}
}

func (m *multiWire) take(p, b []byte) int {
	n := copy(p, b)
	b = b[:cap(b)]
	multiReadPool.Put(&b)
	return n
}

// Write sends a sealed packet on the wire of the path in its header. Anything
// that is not one -- a handshake -- goes on the first.
func (m *multiWire) Write(p []byte) (int, error) {
	path := 0
	if len(p) >= 12 && p[0]|p[1]|p[2]|p[3] != 0 {
		if q := int(p[4] & 0x7f); q < len(m.wires) {
			path = q
		}
	}
	return m.wires[path].Write(p)
}

func (m *multiWire) SetReadDeadline(t time.Time) error {
	m.mu.Lock()
	m.deadline = t
	m.mu.Unlock()
	return nil
}

func (m *multiWire) Close() error {
	var err error
	m.once.Do(func() {
		close(m.closed)
		for _, w := range m.wires {
			if cerr := w.Close(); cerr != nil && err == nil {
				err = cerr
			}
		}
	})
	return err
}
