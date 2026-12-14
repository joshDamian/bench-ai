package bench

// One HTTPS port per App on a tailnet (docs/SYSTEMS.md section 10, 2026-12-14). A tailnet's
// DNS (MagicDNS) answers machine names only, and Tailscale's certificate covers only the
// machine name, so <slug>.apps.<machine>.ts.net never resolves: every "Open in browser" link
// failed. A different port is a different origin to a browser, so each App gets its own port
// on the machine name instead: Bench listens for the App on a loopback port and asks
// Tailscale to serve that port over HTTPS on the tailnet only (never Funnel).
//
// Browsers keep cookies per name, not per port, so on a tailnet every App on the machine shares
// one cookie jar with Bench: each App's ticket cookie has its own name (appCookieFor), and the
// proxy never forwards Bench's own login cookies to an App (lab_app.go).

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const appPortsSchema = `
  CREATE TABLE IF NOT EXISTS app_ports(slug TEXT PRIMARY KEY,port INTEGER NOT NULL UNIQUE);
`

// appPorts is the server's side: the loopback listener of each App that has a port, and the
// Tailscale entries already made in this process.
type appPorts struct {
	mu        sync.Mutex
	first     int                       // the first tailnet port handed out
	local     func(port int) int        // the loopback port behind a tailnet port
	listeners map[string]net.Listener   // by slug
	served    map[string]bool           // tailscale serve entries made or confirmed, by slug
	serve     func(port, local int) error // asks Tailscale to serve a port; replaced in tests
}

func newAppPorts() *appPorts {
	return &appPorts{
		first:     9441,
		local:     func(p int) int { return p + 1000 },
		listeners: map[string]net.Listener{},
		served:    map[string]bool{},
		serve:     tailscaleServe,
	}
}

// tailscaleServe makes the tailnet-only HTTPS entry for one App port. --bg keeps it across
// restarts of Tailscale and of the machine.
func tailscaleServe(port, local int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, errOut, err := runLimited(ctx, "tailscale", "serve", "--bg", "--https="+strconv.Itoa(port), "http://127.0.0.1:"+strconv.Itoa(local))
	if err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = strings.TrimSpace(firstLine(out))
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("tailscale serve did not take port %d: %s", port, msg)
	}
	return nil
}

// isTailnetHost says whether the person reached Bench on a Tailscale machine name, where App
// subdomains cannot resolve.
func isTailnetHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.HasSuffix(strings.ToLower(strings.Trim(host, "[].")), ".ts.net")
}

// appPortFor gives the App its tailnet port, the same one every time.
func (s *Server) appPortFor(slug string) (int, error) {
	if row := s.Svc.Store.one("SELECT port FROM app_ports WHERE slug=?", slug); row != nil {
		return int(row.Num("port")), nil
	}
	next := s.appPorts.first
	if row := s.Svc.Store.one("SELECT MAX(port) AS m FROM app_ports"); row != nil && int(row.Num("m")) >= next {
		next = int(row.Num("m")) + 1
	}
	s.Svc.Store.exec("INSERT OR IGNORE INTO app_ports(slug,port) VALUES(?,?)", slug, next)
	row := s.Svc.Store.one("SELECT port FROM app_ports WHERE slug=?", slug)
	if row == nil {
		return 0, fmt.Errorf("could not keep a port for %s", slug)
	}
	return int(row.Num("port")), nil
}

// appPortOrigin is the App's origin on a tailnet: https://<machine>:<its port>. It opens the
// App's loopback listener and the Tailscale entry when they are not there yet.
func (s *Server) appPortOrigin(slug, requestHost string) (string, error) {
	machine := requestHost
	if h, _, err := net.SplitHostPort(requestHost); err == nil {
		machine = h
	}
	port, err := s.appPortFor(slug)
	if err != nil {
		return "", err
	}
	if err := s.openAppListener(slug, port); err != nil {
		return "", err
	}
	s.appPorts.mu.Lock()
	done := s.appPorts.served[slug]
	s.appPorts.mu.Unlock()
	if !done {
		if err := s.appPorts.serve(port, s.appPorts.local(port)); err != nil {
			return "", err
		}
		s.appPorts.mu.Lock()
		s.appPorts.served[slug] = true
		s.appPorts.mu.Unlock()
	}
	return "https://" + machine + ":" + strconv.Itoa(port), nil
}

// openAppListener serves one App, and only that App, on its loopback port.
func (s *Server) openAppListener(slug string, port int) error {
	s.appPorts.mu.Lock()
	defer s.appPorts.mu.Unlock()
	if _, ok := s.appPorts.listeners[slug]; ok {
		return nil
	}
	local := s.appPorts.local(port)
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
	if err != nil {
		return fmt.Errorf("could not listen for %s on 127.0.0.1:%d: %v", slug, local, err)
	}
	s.appPorts.listeners[slug] = ln
	srv := &http.Server{ReadHeaderTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic on the %s App port: %v", slug, rec)
				writeJSON(w, r, O("error", fmt.Sprint(rec)), 500)
			}
		}()
		s.serveApp(w, r, slug)
	})}
	go srv.Serve(ln)
	return nil
}

// reopenAppPorts brings back, at start, the listeners of the Apps that had a port. Their
// Tailscale entries outlive Bench (--bg), so only the listeners are needed.
func (s *Server) reopenAppPorts() {
	for _, row := range s.Svc.Store.all("SELECT slug,port FROM app_ports") {
		slug := row.Str("slug")
		if err := s.openAppListener(slug, int(row.Num("port"))); err != nil {
			log.Printf("App port for %s: %v", slug, err)
			continue
		}
		s.appPorts.mu.Lock()
		s.appPorts.served[slug] = true
		s.appPorts.mu.Unlock()
	}
}

// closeAppPorts stops the loopback listeners (the Tailscale entries stay, for the next start).
func (s *Server) closeAppPorts() {
	s.appPorts.mu.Lock()
	defer s.appPorts.mu.Unlock()
	for slug, ln := range s.appPorts.listeners {
		ln.Close()
		delete(s.appPorts.listeners, slug)
	}
}
