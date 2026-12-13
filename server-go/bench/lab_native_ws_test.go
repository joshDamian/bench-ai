package bench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A native client's App frame carries the App's WebSocket through the native route
// (/api/v1/units/:id/app/...): the upgrade goes to the App proxy, not to Bench's own sockets.
// The App's ticket is required, and Bench's token never reaches the App.
func TestNativeAppRouteCarriesTheAppsWebSocket(t *testing.T) {
	var sawAuth, sawTicket string
	_, s, _, _, _ := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth, sawTicket = r.Header.Get("Authorization"), r.Header.Get("X-Bench-App-Ticket")
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.CloseNow()
		c.SetReadLimit(1 << 20)
		for {
			typ, msg, err := c.Read(r.Context())
			if err != nil {
				return
			}
			c.Write(r.Context(), typ, append([]byte("echo: "), msg...))
		}
	}))
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	host := strings.TrimPrefix(ts.URL, "http://")
	rec := doRequest(s, "POST", "http://"+host+"/api/v1/units/demo/open", host, nil, nil)
	if rec.Code != 200 {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	ticket := ParseJSON(rec.Body.String()).(*Obj).Str("ticket")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Without the App's ticket the upgrade is refused.
	if _, _, err := websocket.Dial(ctx, "ws://"+host+"/api/v1/units/demo/app/live", nil); err == nil {
		t.Fatal("a socket opened without the App's ticket")
	}

	h := http.Header{}
	h.Set("X-Bench-App-Ticket", ticket)
	h.Set("Authorization", "Bearer bench-token")
	c, resp, err := websocket.Dial(ctx, "ws://"+host+"/api/v1/units/demo/app/live", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		code := 0
		if resp != nil {
			code = resp.StatusCode
		}
		t.Fatalf("the App's socket did not open through the native route: %v (status %d)", err, code)
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	for _, m := range []string{"hello", strings.Repeat("x", 200000)} {
		if err := c.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
			t.Fatal(err)
		}
		_, got, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "echo: "+m {
			t.Fatalf("echo of %d bytes came back as %d bytes", len(m), len(got))
		}
	}
	c.Close(websocket.StatusNormalClosure, "")
	if sawAuth != "" || sawTicket != "" {
		t.Fatalf("Bench's token or ticket reached the App: auth=%q ticket=%q", sawAuth, sawTicket)
	}
}
