package bench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A device reads the project list once, when it connects. A project added, renamed or removed
// while it is connected must reach it as a message, or the device shows an old list until it
// reconnects (a project added at 01:20 on 2026-12-14 never showed on the phone).
func TestConnectedDevicesHearWhenTheProjectListChanges(t *testing.T) {
	svc := labService(t)
	ts := httptest.NewServer(NewServer(svc, AppRoot))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	next := func(kind string) {
		t.Helper()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatalf("no %q message: %v", kind, err)
			}
			if o, ok := ParseJSON(string(b)).(*Obj); ok && o.Str("type") == kind {
				return
			}
		}
	}
	next("hello")

	dir := filepath.Join(t.TempDir(), "tennis-clash-pipeline")
	os.MkdirAll(dir, 0o755)
	post := func(method, path, body string) *http.Response {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if resp := post("POST", "/api/projects", `{"path":"`+dir+`","init":true}`); resp.StatusCode != 200 {
		t.Fatalf("add project: %d", resp.StatusCode)
	}
	next("projects")
	p := svc.Store.ProjectByPath(dir)
	if p == nil {
		t.Fatal("the project was not saved")
	}
	post("PATCH", "/api/projects/"+p.Str("id"), `{"name":"Tennis pipeline"}`)
	next("projects")
	post("DELETE", "/api/projects/"+p.Str("id"), ``)
	next("projects")
}
