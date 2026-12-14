package bench

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// On a tailnet an App opens on its own HTTPS port of the machine name, because App subdomains
// of a .ts.net name never resolve. The port is the App's every time, its loopback listener
// serves that App only, Tailscale is asked once, and Bench's own cookies never reach the App.
func TestAnAppOnATailnetOpensOnItsOwnPort(t *testing.T) {
	svc, s, slug, _, seen := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "app page")
	}))
	t.Cleanup(s.closeAppPorts)
	first, local := freePort(t), freePort(t)
	s.appPorts.first = first
	s.appPorts.local = func(p int) int { return local + (p - first) }
	var asked [][2]int
	s.appPorts.serve = func(port, l int) error { asked = append(asked, [2]int{port, l}); return nil }

	res, err := svc.Lab.OpenApp(slug, "", "http", "box.tail1234.ts.net:8443")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigin := "https://box.tail1234.ts.net:" + strconv.Itoa(first)
	if res.Str("origin") != wantOrigin || !strings.HasPrefix(res.Str("url"), wantOrigin+"/dash?bench_app_ticket=") {
		t.Fatalf("origin %q url %q, want %s", res.Str("origin"), res.Str("url"), wantOrigin)
	}
	if len(asked) != 1 || asked[0] != [2]int{first, local} {
		t.Fatalf("tailscale serve was asked %v, want once for %d -> %d", asked, first, local)
	}
	again, err := svc.Lab.OpenApp(slug, "", "http", "box.tail1234.ts.net:8443")
	if err != nil || again.Str("origin") != wantOrigin || len(asked) != 1 {
		t.Fatalf("a second open must reuse the port and the entry: %v %q %v", err, again.Str("origin"), asked)
	}

	// The loopback port is the App: the ticket in the URL sets the App's own cookie.
	u, _ := url.Parse(res.Str("url"))
	base := "http://127.0.0.1:" + strconv.Itoa(local)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(base + u.RequestURI())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "app page" {
		t.Fatalf("the App's port answered %d %q", resp.StatusCode, body)
	}
	var ticket string
	for _, c := range resp.Cookies() {
		if c.Name == "bench_app_ticket_"+slug {
			ticket = c.Value
		}
		if c.Name == "bench_app_ticket" {
			t.Fatal("the shared ticket cookie name would let one App's ticket overwrite another's")
		}
	}
	if ticket == "" {
		t.Fatalf("no per-App ticket cookie: %v", resp.Header.Values("Set-Cookie"))
	}

	// Later requests carry the jar the machine name shares with Bench: only the App's own
	// cookies may pass.
	req, _ := http.NewRequest("GET", base+"/dash", nil)
	req.Header.Set("Cookie", "bench=bench-token; aic=old; bench_app_ticket_other=x; bench_app_ticket_"+slug+"="+ticket+"; theirs=1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("a request with the App's cookie answered %d", resp.StatusCode)
	}
	last := (*seen)[len(*seen)-1]
	if last.cookie != "theirs=1" {
		t.Fatalf("the App saw cookies %q, want only its own (theirs=1)", last.cookie)
	}

	// Without a ticket the port refuses.
	resp, err = http.Get(base + "/dash")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("no ticket answered %d, want 401", resp.StatusCode)
	}

	// Off a tailnet nothing changes: the subdomain origin, no port, no Tailscale.
	plain, err := svc.Lab.OpenApp(slug, "", "http", "localhost:4317")
	if err != nil || plain.Str("origin") != "http://"+slug+".apps.localhost:4317" || len(asked) != 1 {
		t.Fatalf("off a tailnet: %v %q %v", err, plain.Str("origin"), asked)
	}
}
