package bench

// Apps on workers (docs/SYSTEMS.md section 14b). The App proxy reaches a part placed on a
// worker through a byte tunnel on the worker link (package tunnel): the proxy's transport dials
// the part with the tunnel instead of TCP, so streaming, cookies and WebSockets go through the
// same code as for a part on this server.
//
// The server opens a tunnel only to the listen address of a part placed on that worker, taken
// from the spec the worker was sent; the worker checks the same thing again before it connects.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"bench/server-go/partrun"
	"bench/server-go/tunnel"
)

// tunnelOpenTimeout is how long the server waits for a worker to open a tunnel. The worker
// gives the part 10 seconds to accept.
const tunnelOpenTimeout = 15 * time.Second

// appRoute is where the App proxy sends one App's requests.
type appRoute struct {
	dial      string // the URL host the transport dials
	host      string // the Host header the App sees
	shown     string // the address as messages name it
	workerID  string // set when the part is on a worker
	machine   string // the worker's name
	transport http.RoundTripper
}

// tunnelTarget is one part on a worker, as the tunnel transport reaches it.
type tunnelTarget struct {
	workers                 *Workers
	workerID, unitKey, part string
	listen                  string
}

// tunnelTargets maps the made-up host names the tunnel transport dials to the parts they name.
// A name is a hash of the worker, unit, part and listen address, so pooled connections are
// never shared between two parts, and a part that moves gets a new name.
var tunnelTargets sync.Map

// appTunnelTransport carries App requests to parts on workers. Like appTransport it sets no
// total timeout; idle connections are let go, since each holds a tunnel on the link.
var appTunnelTransport = &http.Transport{
	Proxy:                 nil,
	DisableCompression:    true,
	ResponseHeaderTimeout: 60 * time.Second,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   8,
	DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		v, ok := tunnelTargets.Load(address)
		if !ok {
			return nil, fmt.Errorf("no part is known by the name %s", address)
		}
		t := v.(*tunnelTarget)
		return t.workers.dialTunnel(ctx, t.workerID, t.listen, t.unitKey, t.part)
	},
}

// workerRoute is the route to a part placed on a worker, or nil when the part is not placed
// on one.
func (r *Registry) workerRoute(unitKey string, pt *UnitPart) (*appRoute, error) {
	if unitKey == "" {
		return nil, nil
	}
	row := r.svc.Store.one("SELECT worker_id,spec FROM placements WHERE key=?", unitKey+"\x1f"+pt.Name)
	if row == nil || row.Str("worker_id") == "" {
		return nil, nil
	}
	workerID := row.Str("worker_id")
	machine := "its worker"
	if w := r.svc.Workers().Worker(workerID); w != nil && w.Str("name") != "" {
		machine = w.Str("name")
	}
	var spec partrun.Spec
	if raw := row.Str("spec"); raw != "" {
		json.Unmarshal([]byte(raw), &spec)
	}
	// The address is the one in the spec the worker was sent, not the manifest's: a change the
	// gate has not allowed yet is not running there.
	listen := spec.Listen
	if listen == "" {
		return nil, failf(503, "The part %s is placed on %s but has not been sent there yet. Try again in a moment.", pt.Name, machine)
	}
	host, port, msg := splitListen(listen)
	if msg != "" {
		return nil, failf(409, "The listen address of %s is not usable: %s", pt.Name, msg)
	}
	key := "w-" + Hash(fmt.Sprintf("%p\x1f%s\x1f%s\x1f%s\x1f%s", r.svc.Workers(), workerID, unitKey, pt.Name, listen))[:20] + ".tunnel.invalid:80"
	tunnelTargets.Store(key, &tunnelTarget{workers: r.svc.Workers(), workerID: workerID, unitKey: unitKey, part: pt.Name, listen: listen})
	shownHost := listen
	if host == "tailnet" {
		shownHost = net.JoinHostPort("localhost", strconv.Itoa(port)) // the App's own name for itself is not known here
	}
	return &appRoute{dial: key, host: shownHost, shown: listen + " on " + machine, workerID: workerID,
		machine: machine, transport: appTunnelTransport}, nil
}

// dialTunnel opens a tunnel to an address on a worker. It is the transport's dialer and does
// not itself check the address: the worker refuses any address that is not the listen address
// of the named part placed on it, and the callers here take the address from that placement.
func (w *Workers) dialTunnel(ctx context.Context, workerID, address, unitKey, part string) (net.Conn, error) {
	w.mu.Lock()
	wk := w.live[workerID]
	name := ""
	if wk != nil {
		name = wk.info.Str("name")
	}
	w.mu.Unlock()
	if wk == nil {
		return nil, tunnel.ErrLinkGone
	}
	ctx, cancel := context.WithTimeout(ctx, tunnelOpenTimeout)
	defer cancel()
	return wk.tun.Dial(ctx.Done(), map[string]any{"address": address, "unit_key": unitKey, "part": part},
		"bench", name+"/"+address)
}

// tunnelsOpen is how many tunnels are open to a worker now, and how many were ever opened on
// its current link.
func (w *Workers) tunnelsOpen(workerID string) (int, int64) {
	w.mu.Lock()
	wk := w.live[workerID]
	w.mu.Unlock()
	if wk == nil {
		return 0, 0
	}
	return wk.tun.Open(), wk.tun.Opened()
}

// proxyError answers a request the App proxy could not carry.
func (rt *appRoute) proxyError(w http.ResponseWriter, req *http.Request, err error) {
	if rt.workerID != "" {
		var refused *tunnel.RefusedError
		switch {
		case errors.Is(err, tunnel.ErrLinkGone):
			writeMachineOffline(w, req, rt.machine)
			return
		case errors.As(err, &refused):
			writeJSON(w, req, O("error", rt.machine+" could not reach the App: "+refused.Msg, "code", "down", "machine", rt.machine), 502)
			return
		}
	}
	msg := "The App on " + rt.shown + " did not answer"
	if strings.Contains(err.Error(), "connection refused") {
		msg = "Nothing is listening on " + rt.shown
	}
	writeJSON(w, req, O("error", msg, "code", "down"), 502)
}

// writeMachineOffline is the answer for an App whose worker is not linked. The frame shows a
// page that says so; a client that asks for JSON gets the same words as an error.
func writeMachineOffline(w http.ResponseWriter, r *http.Request, machine string) {
	msg := machine + " is not connected, so this App cannot be reached. It opens again when " + machine + " links to Bench."
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		writeJSON(w, r, O("error", msg, "code", "machine_offline", "machine", machine), 503)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(503)
	name := html.EscapeString(machine)
	fmt.Fprintf(w, `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s is not connected</title></head>
<body><main><h1>%s is not connected</h1>
<p>This App runs on %s. Bench cannot reach it until %s links to Bench again.</p>
<p>Reload this page when %s is back.</p></main></body></html>
`, name, name, name, name, name)
}
