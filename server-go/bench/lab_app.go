package bench

// The App proxy (docs/SYSTEMS.md section 10). An embedded App gets its own origin, so its
// pages cannot call Bench's API with the person's Bench cookie. In the web client the origin
// is <slug>.apps.<bench-host>; in the native clients the same name reaches the same proxy over
// the custom scheme the client handles. The origin authenticates with a short-lived ticket,
// not the Bench token. Unlike the preview proxy it passes the App's own cookies through,
// streams responses as they arrive, and carries WebSockets. A part placed on a worker is
// reached through the worker link's byte tunnel (lab_tunnel.go) with the same proxy.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	appTicketTTL   = 12 * time.Hour
	appCookieName  = "bench_app_ticket"
	appTicketParam = "bench_app_ticket"
)

// appTicket is one person's access to one App's origin. It is a bearer for that origin and
// nothing else: it cannot read Bench's API, and it names one unit.
type appTicket struct {
	slug    string
	unitKey string
	expires time.Time
}

// appTransport is shared by every proxied request, so connections to Apps are reused. It
// never sets a total timeout: a long stream is a normal answer, not a failure.
var appTransport = &http.Transport{
	Proxy:                 nil,
	DisableCompression:    true,
	ResponseHeaderTimeout: 60 * time.Second,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
}

// OpenApp makes a ticket for an App's origin. The origin is built from the slug and the host
// the person reached Bench on, so the proxy sees the same name the client uses.
func (r *Registry) OpenApp(ref, project, scheme, requestHost string) (*Obj, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fail("Name the App by id or slug", 400)
	}
	view, err := r.Unit(ref, project)
	if err != nil {
		return nil, err
	}
	if view.Str("stage") == "archived" {
		return nil, fail("The App is archived", 409)
	}
	u := unitFrom(view.ObjAt("declared"), view.Str("slug"))
	u.ProjectID = view.ObjAt("project").Str("id")
	if u.Open == nil {
		return nil, fail("The App does not say how it opens: add `open:` to its manifest", 409)
	}
	if u.Open.Mode != "embed" {
		return nil, failf(409, "%s opens in %s mode, not in the Bench client.", u.Name, u.Open.Mode)
	}
	if _, err := r.appRoute(context.Background(), u, view.Str("key")); err != nil {
		return nil, err
	}

	// On a tailnet the App has its own HTTPS port on the machine name (lab_app_ports.go);
	// elsewhere it is <slug>.apps.<host>.
	r.appMu.Lock()
	tailnetOrigin := r.appOrigin
	r.appMu.Unlock()
	origin := ""
	if tailnetOrigin != nil {
		o, err := tailnetOrigin(u.Slug, requestHost)
		if err != nil {
			return nil, fail("The App's address on the tailnet could not be made: "+err.Error(), 502)
		}
		origin = o
	}
	if origin == "" {
		host := appOriginHost(u.Slug, requestHost)
		if host == "" {
			return nil, fail("The Bench address is not known, so an App origin cannot be built", 400)
		}
		if scheme == "" {
			scheme = "http"
		}
		origin = scheme + "://" + host
	}
	token, err := newAppToken()
	if err != nil {
		return nil, fail("Could not make a ticket", 500)
	}
	expires := time.Now().Add(appTicketTTL)
	r.appMu.Lock()
	r.dropExpiredTicketsLocked()
	r.appTickets[token] = &appTicket{slug: u.Slug, unitKey: view.Str("key"), expires: expires}
	r.appMu.Unlock()

	start := u.Open.Path
	if start == "" {
		start = "/"
	} else if !strings.HasPrefix(start, "/") {
		start = "/" + start
	}
	full := origin + start + "?" + appTicketParam + "=" + url.QueryEscape(token)
	return O("unit", O("id", view.Str("id"), "slug", u.Slug, "name", u.Name, "key", view.Str("key")),
		"mode", u.Open.Mode, "origin", origin, "url", full, "ticket", token,
		"expires_at", isoTime(expires), "isolate", u.Open.Isolate), nil
}

// SetPublicHost tells the registry which host an agent's App link should name. An agent has
// no request of its own, so it cannot read the host the person used; the server gives it the
// address the person reaches Bench on.
func (r *Registry) SetPublicHost(host string) {
	r.appMu.Lock()
	r.publicHost = host
	r.appMu.Unlock()
}

// SetAppOrigin gives the registry the server's way to make an App's tailnet origin.
func (r *Registry) SetAppOrigin(f func(slug, requestHost string) (string, error)) {
	r.appMu.Lock()
	r.appOrigin = f
	r.appMu.Unlock()
}

// PublicHost is the host an agent's App link names.
func (r *Registry) PublicHost() string {
	r.appMu.Lock()
	defer r.appMu.Unlock()
	return r.publicHost
}

// appOriginHost builds <slug>.apps.<host>, keeping the port the person reached Bench on. A
// Bench behind a proxy on 443 has no port to keep; one reached directly on a port needs it,
// or the browser would look for the App on port 80 and find nothing. A loopback IP literal
// is the one case a name can still be made: browsers resolve every *.localhost to loopback,
// so 127.0.0.1 becomes localhost, and the frame embeds instead of showing a DNS error. Any
// other IP literal gives a name that usually cannot be resolved, and the native clients do
// not use it.
func appOriginHost(slug, requestHost string) string {
	host, port := requestHost, ""
	if h, p, err := net.SplitHostPort(requestHost); err == nil {
		host, port = h, p
	}
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		host = "localhost"
	}
	if host == "" || slug == "" {
		return ""
	}
	out := slug + ".apps." + host
	if port != "" {
		out += ":" + port
	}
	return out
}

// appHostSlug reads the App slug from a Host header, and reports whether the host is an App
// origin at all. A plain Bench host is not.
func appHostSlug(host string) (string, bool) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	i := strings.Index(host, ".apps.")
	if i <= 0 {
		return "", false
	}
	slug := host[:i]
	if !slugRe.MatchString(slug) {
		return "", false
	}
	return slug, true
}

func newAppToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// dropExpiredTicketsLocked keeps the map from growing without bound. It also keeps a ticket
// from outliving the day it was made, which is the whole point of a short-lived ticket.
func (r *Registry) dropExpiredTicketsLocked() {
	now := time.Now()
	for k, t := range r.appTickets {
		if t.expires.Before(now) {
			delete(r.appTickets, k)
		}
	}
	if len(r.appTickets) > 2000 {
		for k := range r.appTickets {
			delete(r.appTickets, k)
			if len(r.appTickets) <= 1000 {
				break
			}
		}
	}
}

// appTicketFor validates a presented ticket against the App whose origin was reached.
func (r *Registry) appTicketFor(token, slug string) (*appTicket, bool) {
	if token == "" {
		return nil, false
	}
	r.appMu.Lock()
	t, ok := r.appTickets[token]
	expired := ok && t.expires.Before(time.Now())
	if expired {
		delete(r.appTickets, token)
	}
	r.appMu.Unlock()
	if !ok || expired || t.slug != slug {
		return nil, false
	}
	return t, true
}

// appRoute resolves where the App proxy sends an App's requests. A part placed on a worker is
// reached through the worker link's byte tunnel (lab_tunnel.go); a part on this server is
// dialled at its listen address, as a host:port.
func (r *Registry) appRoute(ctx context.Context, u *Unit, unitKey string) (*appRoute, error) {
	if u.Open == nil {
		return nil, fail("The App does not say how it opens", 409)
	}
	pt := u.part(u.Open.Part)
	if pt == nil && u.Open.Part == "" {
		for _, p := range u.Parts {
			if p.Listen != "" && (pt == nil || pt.Listen == "") {
				pt = p
			}
		}
	}
	if pt == nil {
		return nil, failf(409, "The App's open names no part with a listen address.")
	}
	if pt.Listen == "" {
		return nil, failf(409, "The part %s has no listen address to proxy to.", pt.Name)
	}
	if route, err := r.workerRoute(unitKey, pt); route != nil || err != nil {
		return route, err
	}
	if pt.On != "" && !strings.EqualFold(pt.On, r.machine) && !strings.EqualFold(pt.On, "server") {
		return nil, failf(409, "The part %s runs on %s, which is not a worker enrolled with this Bench, so the App proxy cannot reach it.", pt.Name, pt.On)
	}
	host, port, msg := splitListen(pt.Listen)
	if msg != "" {
		return nil, failf(409, "The listen address of %s is not usable: %s", pt.Name, msg)
	}
	switch host {
	case "localhost":
		host = "127.0.0.1"
	case "tailnet":
		ip, err := r.tailnetAddress(ctx)
		if err != nil {
			return nil, fail("The tailnet address is not known: "+err.Error(), 409)
		}
		host = ip
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	return &appRoute{dial: addr, host: addr, shown: addr, transport: appTransport}, nil
}

// serveRoute checks, before proxying, that a worker's App can be reached at all, so the person
// sees a page that names the machine instead of a failed request.
func (s *Server) serveRoute(w http.ResponseWriter, r *http.Request, route *appRoute) bool {
	if route.workerID != "" && !s.Svc.Workers().Connected(route.workerID) {
		writeMachineOffline(w, r, route.machine)
		return false
	}
	return true
}

// serveApp is the whole App origin. Every request on it is proxied to the App's part after
// the ticket is checked; nothing on it reaches Bench's own routes.
func (s *Server) serveApp(w http.ResponseWriter, r *http.Request, slug string) {
	authErr := func(msg string) {
		writeJSON(w, r, O("error", msg), 401)
	}
	row := s.Svc.Store.all("SELECT declared,stage FROM units WHERE slug=? ORDER BY (stage='live') DESC LIMIT 1", slug)
	if len(row) == 0 {
		writeJSON(w, r, O("error", "No App named "+slug), 404)
		return
	}
	if row[0].Str("stage") == "archived" {
		writeJSON(w, r, O("error", "The App is archived"), 404)
		return
	}
	declared, _ := jsonCol(row[0].Get("declared")).(*Obj)
	if declared == nil {
		writeJSON(w, r, O("error", "The App has no readable manifest"), 409)
		return
	}
	u := unitFrom(declared, slug)
	if u.Open == nil || u.Open.Mode != "embed" {
		writeJSON(w, r, O("error", "The App does not open in the Bench client"), 409)
		return
	}

	// A ticket comes in the URL once, when a frame is first loaded, and in a cookie after
	// that. Native clients may send it as a header.
	token := r.URL.Query().Get(appTicketParam)
	bootstrap := token != ""
	if token == "" {
		if c, err := r.Cookie(appCookieFor(slug)); err == nil {
			token = c.Value
		} else if c, err := r.Cookie(appCookieName); err == nil {
			token = c.Value
		}
	}
	if token == "" {
		token = r.Header.Get("X-Bench-App-Ticket")
		bootstrap = token != ""
	}
	ticket, ok := s.Svc.Lab.appTicketFor(token, slug)
	if !ok {
		authErr("A valid App ticket is needed. Open the App from Bench.")
		return
	}

	route, err := s.Svc.Lab.appRoute(r.Context(), u, ticket.unitKey)
	if err != nil {
		code := 409
		if fe, ok := err.(*HTTPError); ok {
			code = fe.Status
		}
		writeJSON(w, r, O("error", err.Error()), code)
		return
	}

	// The ticket cookie is added to the App's response, not written before it: the proxy copies
	// the App's own Set-Cookie headers over the ones already on the writer.
	cookie := ""
	if bootstrap && r.URL.Query().Get(appTicketParam) != "" {
		q := r.URL.Query()
		q.Del(appTicketParam)
		r.URL.RawQuery = q.Encode()
		cookie = (&http.Cookie{
			Name: appCookieFor(slug), Value: token, Path: "/", HttpOnly: true,
			SameSite: http.SameSiteLaxMode, MaxAge: int(appTicketTTL / time.Second),
			Secure: r.TLS != nil,
		}).String()
	}

	if cookie != "" && route.workerID != "" && !s.Svc.Workers().Connected(route.workerID) {
		w.Header().Add("Set-Cookie", cookie) // so a reload works once the machine is back
	}
	if !s.serveRoute(w, r, route) {
		return
	}
	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = "http"
			req.URL.Host = route.dial
			req.Host = route.host
			// Bench's own cookies (its tickets and its login) are not the App's business. Every
			// other cookie passes: an App with its own login must keep it.
			if ck := req.Header.Get("Cookie"); ck != "" {
				if rest := withoutBenchCookies(ck); rest != "" {
					req.Header.Set("Cookie", rest)
				} else {
					req.Header.Del("Cookie")
				}
			}
			req.Header.Del("X-Bench-App-Ticket")
			req.Header.Set("X-Forwarded-Host", r.Host)
			if r.TLS != nil {
				req.Header.Set("X-Forwarded-Proto", "https")
			} else {
				req.Header.Set("X-Forwarded-Proto", "http")
			}
			req.Header.Set("X-Forwarded-For", r.RemoteAddr)
		},
		Transport:     route.transport,
		FlushInterval: -1, // stream as it arrives: server-sent events and long answers must not stall
		ModifyResponse: func(res *http.Response) error {
			if cookie != "" {
				res.Header.Add("Set-Cookie", cookie)
			}
			// Bench is the shell the App opens in, and this handler is reached only for an App
			// that says `open: {mode: embed}`. An App that refuses to be framed meant to keep
			// strangers out; here the only caller is a person holding a Bench ticket, and the
			// frame is the App's own proxied origin. So the proxy lifts the framing blocks it
			// would otherwise impose on the one window it is meant to appear in.
			res.Header.Del("X-Frame-Options")
			if csp := res.Header.Values("Content-Security-Policy"); len(csp) > 0 {
				res.Header.Del("Content-Security-Policy")
				for _, v := range csp {
					if rest := withoutCSPDirective(v, "frame-ancestors"); rest != "" {
						res.Header.Add("Content-Security-Policy", rest)
					}
				}
			}
			return nil
		},
		ErrorHandler: route.proxyError,
	}
	proxy.ServeHTTP(w, r)
}

// serveNativeApp carries a native client's App frame. The phone's web view asks for
// bench-app://<slug>/<path>; the client sends that path here with the App ticket in a header,
// because a phone over Tailscale cannot resolve <slug>.apps.<host>. The App still runs on its
// own origin: the ticket names one App, and the Bench token, the Bench ticket and the Bench
// cookie are all removed before the request reaches it.
func (s *Server) serveNativeApp(w http.ResponseWriter, r *http.Request, ref, rest string) {
	if rest == "" {
		rest = "/"
	}
	view, err := s.Svc.Lab.Unit(ref, "")
	if err != nil {
		code := 404
		if fe, ok := err.(*HTTPError); ok {
			code = fe.Status
		}
		writeJSON(w, r, O("error", err.Error()), code)
		return
	}
	if view.Str("stage") == "archived" {
		writeJSON(w, r, O("error", "The App is archived"), 404)
		return
	}
	declared := view.ObjAt("declared")
	if declared == nil {
		writeJSON(w, r, O("error", "The App has no readable manifest"), 409)
		return
	}
	u := unitFrom(declared, view.Str("slug"))
	if u.Open == nil || u.Open.Mode != "embed" {
		writeJSON(w, r, O("error", "The App does not open in the Bench client"), 409)
		return
	}
	token := r.Header.Get("X-Bench-App-Ticket")
	if token == "" {
		if c, err := r.Cookie(appCookieFor(u.Slug)); err == nil {
			token = c.Value
		} else if c, err := r.Cookie(appCookieName); err == nil {
			token = c.Value
		}
	}
	if _, ok := s.Svc.Lab.appTicketFor(token, u.Slug); !ok {
		writeJSON(w, r, O("error", "A valid App ticket is needed. Open the App from Bench."), 401)
		return
	}
	route, err := s.Svc.Lab.appRoute(r.Context(), u, view.Str("key"))
	if err != nil {
		code := 409
		if fe, ok := err.(*HTTPError); ok {
			code = fe.Status
		}
		writeJSON(w, r, O("error", err.Error()), code)
		return
	}
	if !s.serveRoute(w, r, route) {
		return
	}

	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = "http"
			req.URL.Host = route.dial
			req.URL.Path = rest
			req.URL.RawPath = ""
			req.Host = route.host
			req.Header.Del("Authorization")
			req.Header.Del("X-Bench-App-Ticket")
			if ck := req.Header.Get("Cookie"); ck != "" {
				if kept := withoutBenchCookies(ck); kept != "" {
					req.Header.Set("Cookie", kept)
				} else {
					req.Header.Del("Cookie")
				}
			}
			req.Header.Set("X-Forwarded-Host", r.Host)
			if r.TLS != nil {
				req.Header.Set("X-Forwarded-Proto", "https")
			} else {
				req.Header.Set("X-Forwarded-Proto", "http")
			}
			req.Header.Set("X-Forwarded-For", r.RemoteAddr)
		},
		Transport:     route.transport,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("X-Frame-Options")
			if csp := res.Header.Values("Content-Security-Policy"); len(csp) > 0 {
				res.Header.Del("Content-Security-Policy")
				for _, v := range csp {
					if kept := withoutCSPDirective(v, "frame-ancestors"); kept != "" {
						res.Header.Add("Content-Security-Policy", kept)
					}
				}
			}
			return nil
		},
		ErrorHandler: route.proxyError,
	}
	proxy.ServeHTTP(w, r)
}

// appCookieFor is one App's ticket cookie. On a tailnet every App on the machine shares one
// cookie jar (cookies ignore the port), so each App's ticket needs a name of its own.
func appCookieFor(slug string) string { return appCookieName + "_" + slug }

// withoutBenchCookies removes Bench's own cookies from a Cookie header: every App ticket and
// Bench's login cookies (bench, aic), which a browser also sends to an App on another port of
// the same machine name. The App's own cookies stay as they were.
func withoutBenchCookies(header string) string {
	parts := strings.Split(header, ";")
	kept := parts[:0]
	for _, p := range parts {
		name := strings.TrimSpace(strings.SplitN(p, "=", 2)[0])
		if name == "bench" || name == "aic" || name == appCookieName || strings.HasPrefix(name, appCookieName+"_") {
			continue
		}
		kept = append(kept, p)
	}
	return strings.TrimSpace(strings.Join(kept, ";"))
}

// withoutCookie removes one cookie from a Cookie header and leaves the rest as they were.
func withoutCookie(header, name string) string {
	parts := strings.Split(header, ";")
	kept := parts[:0]
	for _, p := range parts {
		if strings.TrimSpace(strings.SplitN(p, "=", 2)[0]) == name {
			continue
		}
		kept = append(kept, p)
	}
	return strings.TrimSpace(strings.Join(kept, ";"))
}

// withoutCSPDirective returns a Content-Security-Policy header value with one directive
// removed, and "" when that directive was all it held. Directives are ';'-separated and a
// directive name is the first token of its segment.
func withoutCSPDirective(policy, directive string) string {
	kept := make([]string, 0, 4)
	for _, part := range strings.Split(policy, ";") {
		f := strings.Fields(part)
		if len(f) > 0 && strings.EqualFold(f[0], directive) {
			continue
		}
		if strings.TrimSpace(part) != "" {
			kept = append(kept, strings.TrimSpace(part))
		}
	}
	return strings.Join(kept, "; ")
}
