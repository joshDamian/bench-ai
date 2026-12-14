package bench

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"bench/server-go/partrun"
	"bench/server-go/tunnel"
	bworker "bench/server-go/worker"
)

// Apps on workers end to end (lab_tunnel.go, package tunnel, worker/tunnel.go): a real worker is
// linked over the server's websocket and placed an App part; the App listens on this machine,
// and every request the test makes goes browser -> App origin -> App proxy -> tunnel on the
// worker link -> worker -> App.

// tunnelRig is one App placed on one in-process worker.
type tunnelRig struct {
	svc      *Service
	front    *httptest.Server // the App origin, as a browser reaches it
	ticket   string
	workerID string
	unitKey  string
	listen   string
	parts    *bworker.Parts
	conn     *bworker.Conn
	stop     context.CancelFunc
	served   chan struct{}
}

func newTunnelRig(t *testing.T, upstream http.Handler) *tunnelRig {
	t.Helper()
	app := httptest.NewServer(upstream)
	t.Cleanup(app.Close)
	appURL, _ := url.Parse(app.URL)

	svc := labService(t)
	s := NewServer(svc, AppRoot)
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	labProject(t, svc, "lab", map[string]string{".bench/units/far-desk.yaml": `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N3AB
kind: app
stage: live
name: Far desk
parts:
  web:
    kind: service
    run: exec sleep 300
    listen: ` + appURL.Host + `
    needs: [gpu]
    restart: always
open: { mode: embed, part: web }
`})
	enroled, token := enrolWorker(t, ts.URL, O("name", "Rig", "platform", "linux", "labels", []any{"gpu"}, "slots", 1))
	native := partrun.NewNative(t.TempDir())
	t.Cleanup(native.Close)
	t.Cleanup(func() { native.Stop(context.Background(), &partrun.Spec{Slug: "far-desk", Name: "web"}) })
	parts := bworker.NewPartsWith(native)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	conn, err := bworker.DialWith(ctx, bworker.Config{Server: ts.URL, Token: token, Name: "Rig", Platform: "linux",
		Labels: []string{"gpu"}, Kinds: []string{"exec"}, Slots: 1}, parts)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { conn.Serve(ctx); close(served) }()
	waitLong(t, "the worker to say hello", func() bool {
		w := svc.Workers().Worker(enroled.Str("id"))
		return w != nil && truthy(w.Get("online")) && w.Str("supervisor") == "native"
	})
	view, err := svc.Lab.Unit("far-desk", "")
	if err != nil {
		t.Fatal(err)
	}
	key := view.Str("key")
	waitLong(t, "the App part to be placed on the worker", func() bool {
		svc.Lab.Supervise()
		return parts.ListenOf(key, "web") == appURL.Host
	})

	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/far-desk/open", "localhost:4781", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "far-desk.apps.localhost" // what a client's DNS does for the App origin
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	return &tunnelRig{svc: svc, front: front, ticket: res.Str("ticket"), workerID: enroled.Str("id"), unitKey: key,
		listen: appURL.Host, parts: parts, conn: conn, stop: cancel, served: served}
}

func (rig *tunnelRig) request(t *testing.T, method, path string, body io.Reader, cookie string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, rig.front.URL+path, body)
	ck := appCookieFor("far-desk") + "=" + rig.ticket
	if cookie != "" {
		ck = cookie + "; " + ck
	}
	req.Header.Set("Cookie", ck)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the body: %v", err)
	}
	return string(b)
}

func TestAnAppOnAWorkerOpensThroughTheTunnel(t *testing.T) {
	release := make(chan struct{})
	var seenCookie, seenHost string
	var seenMu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "the far desk")
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: two\n\n")
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		io.Copy(w, r.Body)
	})
	mux.HandleFunc("/cookie", func(w http.ResponseWriter, r *http.Request) {
		seenMu.Lock()
		seenCookie, seenHost = r.Header.Get("Cookie"), r.Host
		seenMu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "app_session", Value: "from-app", Path: "/"})
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/n/", func(w http.ResponseWriter, r *http.Request) {
		n := strings.TrimPrefix(r.URL.Path, "/n/")
		fmt.Fprint(w, strings.Repeat(n+",", 20000)) // ~100 KB, past the first window
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("b"), 64<<10)
		for i := 0; i < 512; i++ { // 32 MB: more than every socket buffer on the way
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/socket", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		c.SetReadLimit(4 << 20)
		for {
			typ, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if err := c.Write(r.Context(), typ, append([]byte("echo:"), data...)); err != nil {
				return
			}
		}
	})
	rig := newTunnelRig(t, mux)

	t.Run("a page", func(t *testing.T) {
		resp := rig.request(t, "GET", "/", nil, "")
		if body := readAll(t, resp); resp.StatusCode != 200 || body != "the far desk" {
			t.Fatalf("%d %q", resp.StatusCode, body)
		}
		// It went through the tunnel: the worker's link opened one. Nothing else reaches the App.
		if _, opened := rig.svc.Workers().tunnelsOpen(rig.workerID); opened == 0 {
			t.Fatal("the page was served without a tunnel on the worker link")
		}
	})

	t.Run("server-sent events arrive as they are sent", func(t *testing.T) {
		resp := rig.request(t, "GET", "/events", nil, "")
		defer resp.Body.Close()
		r := bufio.NewReader(resp.Body)
		first, err := r.ReadString('\n')
		if err != nil || first != "data: one\n" {
			t.Fatalf("first event %q %v", first, err)
		}
		// The second event is not even written until the first has arrived here.
		r.ReadString('\n')
		close(release)
		second, err := r.ReadString('\n')
		if err != nil || second != "data: two\n" {
			t.Fatalf("second event %q %v", second, err)
		}
	})

	t.Run("a POST body of 1 MB goes and comes back whole", func(t *testing.T) {
		body := make([]byte, 1<<20)
		rand.Read(body)
		resp := rig.request(t, "POST", "/echo", bytes.NewReader(body), "")
		got := readAll(t, resp)
		if resp.StatusCode != 200 || sha256.Sum256([]byte(got)) != sha256.Sum256(body) {
			t.Fatalf("%d: %d bytes back, or not the same bytes", resp.StatusCode, len(got))
		}
	})

	t.Run("cookies pass both ways and the ticket does not", func(t *testing.T) {
		resp := rig.request(t, "GET", "/cookie", nil, "app_session=abc")
		readAll(t, resp)
		seenMu.Lock()
		cookie, host := seenCookie, seenHost
		seenMu.Unlock()
		if !strings.Contains(cookie, "app_session=abc") || strings.Contains(cookie, appCookieFor("far-desk")) {
			t.Fatalf("the App saw cookies %q", cookie)
		}
		if host != rig.listen {
			t.Fatalf("the App saw Host %q, want its listen address %q", host, rig.listen)
		}
		if sc := strings.Join(resp.Header.Values("Set-Cookie"), "; "); !strings.Contains(sc, "app_session=from-app") {
			t.Fatalf("the App's cookie did not come back: %q", sc)
		}
	})

	t.Run("a WebSocket echoes through the proxy", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(rig.front.URL, "http")+"/socket", &websocket.DialOptions{
			HTTPHeader: http.Header{"Cookie": {appCookieFor("far-desk") + "=" + rig.ticket}},
		})
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer ws.Close(websocket.StatusNormalClosure, "")
		ws.SetReadLimit(4 << 20)
		big := bytes.Repeat([]byte("w"), 600<<10) // past the window both ways
		for _, msg := range [][]byte{[]byte("hi"), big} {
			if err := ws.Write(ctx, websocket.MessageText, msg); err != nil {
				t.Fatal(err)
			}
			_, got, err := ws.Read(ctx)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if !bytes.Equal(got, append([]byte("echo:"), msg...)) {
				t.Fatalf("echo of %d bytes came back as %d bytes", len(msg), len(got))
			}
		}
	})

	t.Run("many requests at once", func(t *testing.T) {
		var wg sync.WaitGroup
		errs := make(chan error, 40)
		for i := 0; i < 40; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				req, _ := http.NewRequest("GET", fmt.Sprintf("%s/n/%d", rig.front.URL, i), nil)
				req.Header.Set("Cookie", appCookieFor("far-desk")+"="+rig.ticket)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					errs <- err
					return
				}
				b, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if want := strings.Repeat(fmt.Sprint(i)+",", 20000); err != nil || string(b) != want {
					errs <- fmt.Errorf("request %d: %d bytes, %v", i, len(b), err)
				}
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
	})

	t.Run("a reader that stops does not hold up the others", func(t *testing.T) {
		// A 32 MB answer that nobody reads fills its own tunnel's window and waits there.
		slow := rig.request(t, "GET", "/big", nil, "")
		defer slow.Body.Close()
		start := time.Now()
		for i := 0; i < 10; i++ {
			resp := rig.request(t, "GET", "/", nil, "")
			if body := readAll(t, resp); body != "the far desk" {
				t.Fatalf("request %d beside the stalled one: %q", i, body)
			}
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("ten small requests beside a stalled one took %s", took)
		}
		// Nothing was lost while it waited.
		n, err := io.Copy(io.Discard, slow.Body)
		if err != nil || n != 32<<20 {
			t.Fatalf("the stalled answer: %d bytes, %v", n, err)
		}
	})

	t.Run("a tunnel to anything but the part's listen address is refused by the worker", func(t *testing.T) {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("the worker connected to an address that is not a part's listen")
		}))
		defer other.Close()
		otherHost := strings.TrimPrefix(other.URL, "http://")
		for _, c := range []struct{ what, address, unitKey, part, want string }{
			{"another port", otherHost, rig.unitKey, "web", "not the listen address"},
			{"a part it does not run", rig.listen, rig.unitKey, "nope", "runs no part nope"},
			{"another unit", rig.listen, "someone-else", "web", "runs no part web"},
			{"a host elsewhere", "203.0.113.9:80", rig.unitKey, "web", "not the listen address"},
		} {
			// The low-level dialer, past the server's own check, so the worker's check is what
			// is tested here.
			nc, err := rig.svc.Workers().dialTunnel(context.Background(), rig.workerID, c.address, c.unitKey, c.part)
			var refused *tunnel.RefusedError
			if err == nil {
				nc.Close()
				t.Fatalf("%s: the worker opened it", c.what)
			}
			if !errors.As(err, &refused) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%s: %v", c.what, err)
			}
		}
	})
}

func TestDroppingTheWorkerClosesItsTunnelsAndSaysSo(t *testing.T) {
	upstreamGone := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/hold", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: held\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done() // the worker closed its connection to the App
		close(upstreamGone)
	})
	rig := newTunnelRig(t, mux)

	resp := rig.request(t, "GET", "/hold", nil, "")
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	if line, err := r.ReadString('\n'); err != nil || line != "data: held\n" {
		t.Fatalf("%q %v", line, err)
	}
	if open, _ := rig.svc.Workers().tunnelsOpen(rig.workerID); open == 0 {
		t.Fatal("no tunnel is open for the stream")
	}

	rig.stop()
	<-rig.served

	// The worker closed its side: the App sees its connection end.
	select {
	case <-upstreamGone:
	case <-time.After(5 * time.Second):
		t.Fatal("the App's connection stayed open after the worker dropped")
	}
	// The server closed its side: the open stream ends.
	ended := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, r); ended <- err }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the open stream did not end when the worker dropped")
	}
	if n := rig.conn.TunnelsOpen(); n != 0 {
		t.Fatalf("the worker still holds %d tunnels", n)
	}

	// The App now shows a page that names the machine.
	req, _ := http.NewRequest("GET", rig.front.URL+"/", nil)
	req.Header.Set("Cookie", appCookieFor("far-desk")+"="+rig.ticket)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	page, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, page)
	if page.StatusCode != 503 || !strings.Contains(page.Header.Get("Content-Type"), "text/html") ||
		!strings.Contains(body, "<h1>Rig is not connected</h1>") {
		t.Fatalf("%d %s %q", page.StatusCode, page.Header.Get("Content-Type"), body)
	}
	// A client that asks for JSON gets the same words and a code it can act on.
	req, _ = http.NewRequest("GET", rig.front.URL+"/api/thing", nil)
	req.Header.Set("Cookie", appCookieFor("far-desk")+"="+rig.ticket)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	obj, _ := ParseJSON(readAll(t, res)).(*Obj)
	if res.StatusCode != 503 || obj.Str("code") != "machine_offline" || !strings.Contains(obj.Str("error"), "Rig is not connected") {
		t.Fatalf("%d %s", res.StatusCode, ToJSON(obj))
	}
}
