package worker

// The worker's end of the byte tunnel (docs/SYSTEMS.md section 14b, "Apps on workers"; the
// protocol is in package tunnel). The server asks for a TCP connection to a part on this
// machine; the worker opens it only when the address is the listen address of a part placed on
// it, and only to this machine. It never connects to a host the server names.

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	"bench/server-go/partrun"
)

// tunnelDialTimeout is how long the worker waits for a part to accept a connection.
const tunnelDialTimeout = 10 * time.Second

// openTunnel answers one tunnel_open.
func (c *Conn) openTunnel(ctx context.Context, msg map[string]any) {
	f, _ := msg["id"].(float64)
	id := uint32(f)
	if id == 0 {
		return
	}
	address, unitKey, part := str(msg["address"]), str(msg["unit_key"]), str(msg["part"])
	if c.parts == nil {
		c.tun.Refuse(id, "This worker runs no parts.")
		return
	}
	listen := c.parts.ListenOf(unitKey, part)
	if listen == "" {
		c.tun.Refuse(id, "This worker runs no part "+part+" with a listen address for that unit.")
		return
	}
	if listen != address {
		c.tun.Refuse(id, address+" is not the listen address of "+part+" on this worker.")
		return
	}
	target, err := localDialAddress(ctx, listen)
	if err != nil {
		c.tun.Refuse(id, err.Error())
		return
	}
	dctx, cancel := context.WithTimeout(ctx, tunnelDialTimeout)
	defer cancel()
	nc, err := (&net.Dialer{}).DialContext(dctx, "tcp", target)
	if err != nil {
		why := part + " did not accept a connection on " + target + ": " + err.Error()
		if errors.Is(err, syscall.ECONNREFUSED) {
			why = "Nothing is listening on " + target + " on this worker."
		}
		c.tun.Refuse(id, why)
		return
	}
	if err := c.tun.Accept(id, nc); err != nil {
		c.log("tunnel %d: %v", id, err)
	}
}

// localDialAddress turns a part's listen address into one to dial on this machine. localhost
// and an unspecified address (0.0.0.0, ::) mean loopback, tailnet means this machine's tailnet
// address, and any other IP must belong to this machine.
func localDialAddress(ctx context.Context, listen string) (string, error) {
	host, port, msg := partrun.SplitListen(listen)
	if msg != "" {
		return "", errors.New("The listen address " + listen + " is not usable: " + msg)
	}
	switch host {
	case "localhost":
		host = "127.0.0.1"
	case "tailnet":
		ip, err := partrun.TailnetAddress(ctx)
		if err != nil {
			return "", errors.New("The tailnet address of this worker is not known: " + err.Error())
		}
		host = ip
	default:
		ip := net.ParseIP(host)
		switch {
		case ip.IsUnspecified() && ip.To4() != nil:
			host = "127.0.0.1"
		case ip.IsUnspecified():
			host = "::1"
		case ip.IsLoopback():
		case !isLocalIP(ip):
			return "", errors.New(listen + " is not an address on this worker.")
		}
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)), nil
}

func isLocalIP(ip net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// ListenOf is the listen address of a part placed on this worker, or "".
func (p *Parts) ListenOf(unitKey, part string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.specs {
		if s.UnitKey == unitKey && s.Name == part {
			return s.Listen
		}
	}
	return ""
}

// TunnelsOpen is how many tunnels the server holds open to this worker now.
func (c *Conn) TunnelsOpen() int { return c.tun.Open() }
