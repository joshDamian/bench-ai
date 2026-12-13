package bench

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Pins are the server's, so the phone and the Mac show the same Home: pin, list, unpin.
func TestPinsRoundTripOverHTTP(t *testing.T) {
	svc := labService(t)
	ts := httptest.NewServer(NewServer(svc, AppRoot))
	defer ts.Close()
	call := func(method, body string) (int, *Obj) {
		req, _ := http.NewRequest(method, ts.URL+"/api/v1/pins", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		o, _ := ParseJSON(string(b)).(*Obj)
		return resp.StatusCode, o
	}
	if code, res := call("GET", ""); code != 200 || len(arr(res.Get("pins"))) != 0 {
		t.Fatalf("empty pins: %d %s", code, ToJSON(res))
	}
	call("POST", `{"kind":"unit","id":"U1","pinned":true}`)
	call("POST", `{"kind":"project","id":"P1","pinned":true}`)
	call("POST", `{"kind":"unit","id":"U1","pinned":true}`) // twice is still one pin
	code, res := call("GET", "")
	pins := objs(res.Get("pins"))
	if code != 200 || len(pins) != 2 || pins[0].Str("id") != "U1" || pins[1].Str("kind") != "project" {
		t.Fatalf("after pinning: %d %s", code, ToJSON(res))
	}
	if _, res := call("POST", `{"kind":"unit","id":"U1","pinned":false}`); len(arr(res.Get("pins"))) != 1 {
		t.Fatalf("after unpinning: %s", ToJSON(res))
	}
	if code, _ := call("POST", `{"kind":"session","id":"S1","pinned":true}`); code != 400 {
		t.Fatalf("an unknown kind answered %d, want 400", code)
	}
}
