// Package tunnel is the byte tunnel the worker link carries (docs/SYSTEMS.md section 14b, "Apps
// on workers"). The server asks a worker to open a TCP connection to an address on that
// machine; bytes then flow both ways over the link until either side closes.
//
// Control messages are JSON text frames on the link:
//
//	server -> worker  {"type":"tunnel_open","id":7,"address":"127.0.0.1:8080","unit_key":"...","part":"web"}
//	worker -> server  {"type":"tunnel_ready","id":7}  or  {"type":"tunnel_error","id":7,"error":"..."}
//	either way        {"type":"tunnel_close","id":7}
//	either way        {"type":"tunnel_ack","id":7,"n":65536}
//
// Data is a binary frame: four bytes of tunnel id (big-endian), then the payload, at most
// MaxChunk bytes.
//
// Flow control: each side may have at most Window bytes of one tunnel in flight (queued or
// sent, and not yet acknowledged by the other side). The receiver acknowledges bytes as the
// reader takes them. So a frame that arrives always fits its tunnel's buffer, the link's read
// loop never waits for a slow reader, and one slow App cannot hold up the others or the link's
// own messages.
//
// Every tunnel's data goes out through one pump per link, one frame at a time, so a message
// the link sends for another reason waits for at most one frame. Acknowledgements go ahead of
// data in the pump. A tunnel_close goes behind its tunnel's data, so the last bytes are not
// overtaken by the close.
package tunnel

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// Window is how many bytes of one tunnel may be in flight in one direction.
	Window = 256 << 10
	// MaxChunk is the largest payload of one data frame.
	MaxChunk = 32 << 10
	// ackEvery is how many bytes a reader takes before it acknowledges them.
	ackEvery  = Window / 4
	headerLen = 4
)

// ErrLinkGone is the error of every tunnel when the link under it closes.
var ErrLinkGone = errors.New("the machine is not connected")

// errClosedByPeer is a write to a tunnel the other side has closed.
var errClosedByPeer = errors.New("the other side closed the connection")

// RefusedError is the worker's answer when it will not open, or cannot open, a tunnel.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

// Link is what a tunnel needs from the link: a way to send a JSON text message and a binary
// message. Both must be safe for concurrent use.
type Link interface {
	Text(raw []byte) error
	Binary(frame []byte) error
}

type item struct {
	frame []byte // a data frame, or nil for a control message
	ctrl  []byte
}

// Mux is every tunnel on one link.
type Mux struct {
	link Link

	mu     sync.Mutex
	conns  map[uint32]*Conn
	next   uint32
	urgent []item // acknowledgements: no order to keep, so they go first
	queue  []item // data and closes, in order
	closed bool
	wake   chan struct{}
	done   chan struct{}

	opened atomic.Int64
}

// NewMux starts the tunnels of one link. Close it when the link ends.
func NewMux(link Link) *Mux {
	m := &Mux{link: link, conns: map[uint32]*Conn{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go m.pump()
	return m
}

// Open is how many tunnels are open now.
func (m *Mux) Open() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.conns)
}

// Opened is how many tunnels have ever been opened on this link.
func (m *Mux) Opened() int64 { return m.opened.Load() }

// Close ends every tunnel with ErrLinkGone and stops the pump. It is safe to call more than
// once.
func (m *Mux) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	conns := m.conns
	m.conns = map[uint32]*Conn{}
	m.queue, m.urgent = nil, nil
	close(m.done)
	m.mu.Unlock()
	for _, c := range conns {
		c.fail(ErrLinkGone)
	}
}

func (m *Mux) pump() {
	for {
		m.mu.Lock()
		for len(m.urgent) == 0 && len(m.queue) == 0 && !m.closed {
			m.mu.Unlock()
			select {
			case <-m.wake:
			case <-m.done:
			}
			m.mu.Lock()
		}
		if m.closed {
			m.mu.Unlock()
			return
		}
		var it item
		if len(m.urgent) > 0 {
			it, m.urgent = m.urgent[0], m.urgent[1:]
		} else {
			it, m.queue = m.queue[0], m.queue[1:]
		}
		m.mu.Unlock()
		var err error
		if it.frame != nil {
			err = m.link.Binary(it.frame)
		} else {
			err = m.link.Text(it.ctrl)
		}
		if err != nil {
			// The link cannot be written: every tunnel on it is gone.
			m.Close()
			return
		}
	}
}

func (m *Mux) enqueue(it item, urgent bool) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if urgent {
		m.urgent = append(m.urgent, it)
	} else {
		m.queue = append(m.queue, it)
	}
	m.mu.Unlock()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func control(fields map[string]any) []byte {
	raw, _ := json.Marshal(fields)
	return raw
}

func (m *Mux) forget(id uint32, c *Conn) {
	m.mu.Lock()
	if m.conns[id] == c {
		delete(m.conns, id)
	}
	m.mu.Unlock()
}

func (m *Mux) get(id uint32) *Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conns[id]
}

// Dial asks the other side to open a tunnel and waits for its answer. fields go into the
// tunnel_open message with the id the mux picks; they name what to connect to.
func (m *Mux) Dial(done <-chan struct{}, fields map[string]any, local, remote string) (net.Conn, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrLinkGone
	}
	m.next++
	if m.next == 0 {
		m.next = 1
	}
	id := m.next
	c := newConn(m, id, local, remote)
	c.ready = make(chan error, 1)
	m.conns[id] = c
	m.mu.Unlock()

	msg := map[string]any{}
	for k, v := range fields {
		msg[k] = v
	}
	msg["type"], msg["id"] = "tunnel_open", id
	if err := m.link.Text(control(msg)); err != nil {
		m.forget(id, c)
		return nil, ErrLinkGone
	}
	select {
	case err := <-c.ready:
		if err != nil {
			m.forget(id, c)
			return nil, err
		}
		m.opened.Add(1)
		return c, nil
	case <-c.dead:
		m.forget(id, c)
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		if err == nil {
			err = ErrLinkGone
		}
		return nil, err
	case <-done:
		// The caller gave up. If the other side opens it after all, it is told to close it.
		c.Close()
		return nil, errors.New("the tunnel did not open in time")
	}
}

// Accept takes a connection the other side asked for: it registers the tunnel, says it is
// ready, and copies bytes both ways until either end closes.
func (m *Mux) Accept(id uint32, nc net.Conn) error {
	c := newConn(m, id, "tunnel", nc.RemoteAddr().String())
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		nc.Close()
		return ErrLinkGone
	}
	if m.conns[id] != nil {
		m.mu.Unlock()
		nc.Close()
		return fmt.Errorf("tunnel %d is already open", id)
	}
	m.conns[id] = c
	m.mu.Unlock()
	// Ready is written before any data is queued, so the other side always hears it first.
	if err := m.link.Text(control(map[string]any{"type": "tunnel_ready", "id": id})); err != nil {
		m.forget(id, c)
		nc.Close()
		return ErrLinkGone
	}
	m.opened.Add(1)
	go func() {
		io.Copy(nc, c) // the server's bytes to the App
		nc.Close()
		c.Close()
	}()
	go func() {
		io.Copy(c, nc) // the App's bytes to the server
		c.Close()
		nc.Close()
	}()
	return nil
}

// Refuse answers a tunnel_open that will not be opened.
func (m *Mux) Refuse(id uint32, why string) {
	m.link.Text(control(map[string]any{"type": "tunnel_error", "id": id, "error": why}))
}

// HandleBinary takes one data frame from the link. It never waits.
func (m *Mux) HandleBinary(frame []byte) {
	if len(frame) < headerLen {
		return
	}
	id := binary.BigEndian.Uint32(frame)
	c := m.get(id)
	if c == nil {
		return // a tunnel this side has closed already
	}
	if !c.deliver(frame[headerLen:]) {
		// The other side sent past its window. It does not keep the protocol, so the tunnel ends.
		c.fail(errors.New("the other side sent more than the tunnel allows"))
		m.forget(id, c)
		m.enqueue(item{ctrl: control(map[string]any{"type": "tunnel_close", "id": id})}, false)
	}
}

// HandleControl takes one tunnel message from the link. It never waits.
func (m *Mux) HandleControl(typ string, id uint32, n int64, errText string) {
	c := m.get(id)
	switch typ {
	case "tunnel_ready":
		if c == nil || c.ready == nil {
			// Opened after this side gave up on it: the other side must close it again.
			m.enqueue(item{ctrl: control(map[string]any{"type": "tunnel_close", "id": id})}, false)
			return
		}
		select {
		case c.ready <- nil:
		default:
		}
	case "tunnel_error":
		if c != nil && c.ready != nil {
			if errText == "" {
				errText = "the tunnel was refused"
			}
			select {
			case c.ready <- &RefusedError{Msg: errText}:
			default:
			}
		}
	case "tunnel_close":
		if c != nil {
			c.closedByPeer()
			m.forget(id, c)
		}
	case "tunnel_ack":
		if c != nil && n > 0 {
			c.acked(n)
		}
	}
}

// --- one tunnel ------------------------------------------------------------------------------

// Conn is one tunnel, as a net.Conn. On the server it is the App proxy's connection to a part
// on a worker; on the worker it is the server's end of a TCP connection to the part.
type Conn struct {
	m             *Mux
	id            uint32
	local, remote addr
	ready         chan error // set while Dial waits for the other side's answer

	wmu sync.Mutex // one writer at a time keeps the bytes in order

	mu         sync.Mutex
	buf        []byte
	unacked    int64 // bytes the reader took and this side has not acknowledged yet
	inflight   int64 // bytes written and not yet acknowledged by the other side
	peerClosed bool
	closed     bool
	err        error
	rdl, wdl   time.Time
	readable   chan struct{}
	writable   chan struct{}
	dead       chan struct{} // closed when the tunnel ends for any reason
	deadDone   bool
}

type addr struct{ s string }

func (a addr) Network() string { return "tunnel" }
func (a addr) String() string  { return a.s }

func newConn(m *Mux, id uint32, local, remote string) *Conn {
	return &Conn{m: m, id: id, local: addr{local}, remote: addr{remote},
		readable: make(chan struct{}, 1), writable: make(chan struct{}, 1), dead: make(chan struct{})}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// endLocked marks the tunnel as over for waiters. Callers hold c.mu.
func (c *Conn) endLocked() {
	if !c.deadDone {
		c.deadDone = true
		close(c.dead)
	}
}

func (c *Conn) deliver(p []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.err != nil {
		return true // nobody reads it now; drop it
	}
	if len(c.buf)+len(p) > Window {
		return false
	}
	c.buf = append(c.buf, p...)
	signal(c.readable)
	return true
}

func (c *Conn) acked(n int64) {
	c.mu.Lock()
	c.inflight -= n
	if c.inflight < 0 {
		c.inflight = 0
	}
	c.mu.Unlock()
	signal(c.writable)
}

func (c *Conn) closedByPeer() {
	c.mu.Lock()
	c.peerClosed = true
	c.endLocked()
	c.mu.Unlock()
}

func (c *Conn) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.endLocked()
	c.mu.Unlock()
}

// wait blocks until ch is signalled, the tunnel ends, or the deadline passes. It reports false
// only for the deadline.
func (c *Conn) wait(ch chan struct{}, dl time.Time) bool {
	if dl.IsZero() {
		select {
		case <-ch:
		case <-c.dead:
		}
		return true
	}
	d := time.Until(dl)
	if d <= 0 {
		return false
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
	case <-c.dead:
	case <-t.C:
		return false
	}
	return true
}

func (c *Conn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		c.mu.Lock()
		if len(c.buf) > 0 && !c.closed {
			n := copy(p, c.buf)
			c.buf = c.buf[n:]
			if len(c.buf) == 0 {
				c.buf = nil // let a large buffer go
			}
			c.unacked += int64(n)
			ack := int64(0)
			if c.unacked >= ackEvery && !c.peerClosed && c.err == nil {
				ack, c.unacked = c.unacked, 0
			}
			c.mu.Unlock()
			if ack > 0 {
				c.m.enqueue(item{ctrl: control(map[string]any{"type": "tunnel_ack", "id": c.id, "n": ack})}, true)
			}
			return n, nil
		}
		switch {
		case c.closed:
			c.mu.Unlock()
			return 0, net.ErrClosed
		case c.err != nil:
			err := c.err
			c.mu.Unlock()
			return 0, err
		case c.peerClosed:
			c.mu.Unlock()
			return 0, io.EOF
		}
		dl := c.rdl
		c.mu.Unlock()
		if !c.wait(c.readable, dl) {
			return 0, os.ErrDeadlineExceeded
		}
	}
}

func (c *Conn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	n := 0
	for len(p) > 0 {
		chunk := len(p)
		if chunk > MaxChunk {
			chunk = MaxChunk
		}
		c.mu.Lock()
		for {
			if c.closed {
				c.mu.Unlock()
				return n, net.ErrClosed
			}
			if c.err != nil {
				err := c.err
				c.mu.Unlock()
				return n, err
			}
			if c.peerClosed {
				c.mu.Unlock()
				return n, errClosedByPeer
			}
			if c.inflight+int64(chunk) <= Window {
				break
			}
			dl := c.wdl
			c.mu.Unlock()
			if !c.wait(c.writable, dl) {
				return n, os.ErrDeadlineExceeded
			}
			c.mu.Lock()
		}
		c.inflight += int64(chunk)
		c.mu.Unlock()
		frame := make([]byte, headerLen+chunk)
		binary.BigEndian.PutUint32(frame, c.id)
		copy(frame[headerLen:], p[:chunk])
		c.m.enqueue(item{frame: frame}, false)
		p = p[chunk:]
		n += chunk
	}
	return n, nil
}

// Close ends the tunnel and tells the other side, after the data already written.
func (c *Conn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.buf = nil
	tell := !c.peerClosed && c.err == nil
	c.endLocked()
	c.mu.Unlock()
	c.m.forget(c.id, c)
	if tell {
		c.m.enqueue(item{ctrl: control(map[string]any{"type": "tunnel_close", "id": c.id})}, false)
	}
	return nil
}

func (c *Conn) LocalAddr() net.Addr  { return c.local }
func (c *Conn) RemoteAddr() net.Addr { return c.remote }

func (c *Conn) SetDeadline(t time.Time) error {
	c.SetReadDeadline(t)
	return c.SetWriteDeadline(t)
}

func (c *Conn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.rdl = t
	c.mu.Unlock()
	signal(c.readable) // a waiting reader looks at the new deadline
	return nil
}

func (c *Conn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.wdl = t
	c.mu.Unlock()
	signal(c.writable)
	return nil
}
