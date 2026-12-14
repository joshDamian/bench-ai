package bench

// Phase 3: every check kind, notifications from events, and the App proxy with its own
// origins and tickets (docs/SYSTEMS.md section 14 item 3).

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// promiseState reads one promise's stored state from a unit.
func promiseState(t *testing.T, svc *Service, slug, promise string) *Obj {
	t.Helper()
	for _, p := range objs(unitBySlug(t, svc, slug).Get("promises")) {
		if p.Str("name") == promise {
			return p.ObjAt("state")
		}
	}
	t.Fatalf("no promise %q on %s", promise, slug)
	return nil
}

// --- fresh ----------------------------------------------------------------------------------

func TestFreshCheckEvaluatesFilesAndFolders(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/files.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Files
promises:
  report-fresh:
    says: The report is fresh.
    check: { fresh: { file: state/report.json, within: 1h } }
  pieces-fresh:
    says: The pieces are fresh.
    check: { fresh: { file: pieces, within: 1h } }
`,
	})
	// A file written now is fresh.
	os.MkdirAll(filepath.Join(dir, "state"), 0o755)
	os.WriteFile(filepath.Join(dir, "state", "report.json"), []byte("{}"), 0o644)
	os.MkdirAll(filepath.Join(dir, "pieces"), 0o755)
	old := time.Now().Add(-3 * time.Hour)
	os.WriteFile(filepath.Join(dir, "pieces", "a.txt"), []byte("a"), 0o644)
	os.Chtimes(filepath.Join(dir, "pieces", "a.txt"), old, old)
	svc.Lab.CheckDue()
	if st := promiseState(t, svc, "files", "report-fresh"); st.Str("state") != "kept" ||
		st.ObjAt("result").Str("status") != "ok" {
		t.Fatalf("a fresh file: %s", ToJSON(st))
	}
	// The newest file in the folder is three hours old, so the folder is stale.
	if st := promiseState(t, svc, "files", "pieces-fresh"); st.Str("state") != "at_risk" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "last changed") {
		t.Fatalf("a stale folder: %s", ToJSON(st))
	}
}

func TestFreshCheckFailsAfterTheWindow(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/files.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Files
promises:
  report-fresh:
    says: The report is fresh.
    check: { fresh: { file: report.json, within: 10m } }
`,
	})
	os.WriteFile(filepath.Join(dir, "report.json"), []byte("{}"), 0o644)
	old := time.Now().Add(-30 * time.Minute)
	os.Chtimes(filepath.Join(dir, "report.json"), old, old)
	svc.Lab.CheckDue()
	st := promiseState(t, svc, "files", "report-fresh")
	res := st.ObjAt("result")
	if st.Str("state") != "at_risk" || res.Str("status") != "fail" ||
		!strings.Contains(res.Str("summary"), "30") || !strings.Contains(res.Str("summary"), "10m") {
		t.Fatalf("%s", ToJSON(st))
	}
}

// --- silence --------------------------------------------------------------------------------

func TestSilenceCheckReadsEachLineOnce(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/logs.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Logs
promises:
  quiet:
    says: The log has no error line.
    check: { silence: { file: app.log, pattern: "ERROR", within: 1s } }
`,
	})
	logPath := filepath.Join(dir, "app.log")
	os.WriteFile(logPath, []byte("started\n"), 0o644)

	svc.Lab.CheckDue()
	if st := promiseState(t, svc, "logs", "quiet"); st.Str("state") != "kept" {
		t.Fatalf("a quiet log: %s", ToJSON(st))
	}

	// A new matching line fails the promise.
	f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("ERROR the thing broke\n")
	f.Close()
	expireAll(svc)
	svc.Lab.CheckDue()
	st := promiseState(t, svc, "logs", "quiet")
	res := st.ObjAt("result")
	if st.Str("state") != "at_risk" || res.Str("status") != "fail" ||
		!strings.Contains(res.Str("summary"), "ERROR the thing broke") {
		t.Fatalf("a matching line: %s", ToJSON(st))
	}
	if n := res.ObjAt("facts").Num("matches"); n != 1 {
		t.Fatalf("matches %v", n)
	}

	// The same line is not read again. Once the window passes, the promise holds even though
	// the old line is still in the file.
	time.Sleep(1200 * time.Millisecond)
	f, _ = os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("still alive\n")
	f.Close()
	expireAll(svc)
	svc.Lab.CheckDue()
	st = promiseState(t, svc, "logs", "quiet")
	if st.Str("state") != "kept" || st.ObjAt("result").Str("status") != "ok" {
		t.Fatalf("a line read once: %s", ToJSON(st))
	}
}

// --- metric ---------------------------------------------------------------------------------

func TestMetricCheckReadsACommandAndBoundsIt(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/shares.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Shares
promises:
  in-band:
    says: The share is between 20 and 80.
    check: { metric: { run: "echo 42", min: 20, max: 80 } }
  too-high:
    says: The share is between 20 and 80.
    check: { metric: { run: "printf 'share: 91\\n'", min: 20, max: 80 } }
  no-number:
    says: The share is between 20 and 80.
    check: { metric: { run: "echo none", min: 20, max: 80 } }
`,
	})
	svc.Lab.CheckDue()
	if st := promiseState(t, svc, "shares", "in-band"); st.Str("state") != "kept" ||
		st.ObjAt("result").ObjAt("facts").Num("number") != 42 {
		t.Fatalf("in band: %s", ToJSON(st))
	}
	if st := promiseState(t, svc, "shares", "too-high"); st.Str("state") != "at_risk" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "above the highest") {
		t.Fatalf("too high: %s", ToJSON(st))
	}
	if st := promiseState(t, svc, "shares", "no-number"); st.Str("state") != "unknown" ||
		st.ObjAt("result").Str("status") != "warn" {
		t.Fatalf("no number: %s", ToJSON(st))
	}
}

func TestMetricCheckReadsAURL(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"queue": 3}`)
	}))
	defer site.Close()
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/queue.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Queue
promises:
  short:
    says: The queue is short.
    check: { metric: { url: "` + site.URL + `", max: 10 } }
`,
	})
	svc.Lab.CheckDue()
	st := promiseState(t, svc, "queue", "short")
	if st.Str("state") != "kept" || st.ObjAt("result").ObjAt("facts").Num("number") != 3 {
		t.Fatalf("%s", ToJSON(st))
	}
}

// --- script ---------------------------------------------------------------------------------

func TestScriptCheckRunsTheManagerContract(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/scripts.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Scripts
promises:
  ok-script:
    says: The ok script holds.
    check: { script: manager/checks/ok.py }
  warn-script:
    says: The warn script holds.
    check:
      script: manager/checks/warn.py
  broken-script:
    says: The broken script holds.
    check: { script: { run: "echo not-json" } }
`,
	})
	os.MkdirAll(filepath.Join(dir, "manager", "checks"), 0o755)
	os.WriteFile(filepath.Join(dir, "manager", "checks", "ok.py"),
		[]byte("#!/usr/bin/env python3\nprint('{\"status\":\"ok\",\"summary\":\"fine\",\"facts\":{\"n\":1},\"action\":\"\"}')\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "manager", "checks", "warn.py"),
		[]byte("#!/usr/bin/env python3\nprint('{\"status\":\"warn\",\"summary\":\"not sure\",\"facts\":{},\"action\":\"\"}')\n"), 0o644)
	svc.Lab.CheckDue()

	if st := promiseState(t, svc, "scripts", "ok-script"); st.Str("state") != "kept" ||
		st.ObjAt("result").Str("summary") != "fine" || st.ObjAt("result").ObjAt("facts").Num("n") != 1 {
		t.Fatalf("ok script: %s", ToJSON(st))
	}
	if st := promiseState(t, svc, "scripts", "warn-script"); st.Str("state") != "unknown" ||
		st.ObjAt("result").Str("status") != "warn" || st.ObjAt("result").Str("summary") != "not sure" {
		t.Fatalf("warn script: %s", ToJSON(st))
	}
	st := promiseState(t, svc, "scripts", "broken-script")
	if st.Str("state") != "at_risk" || st.ObjAt("result").Str("status") != "fail" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "not a JSON object") {
		t.Fatalf("broken script: %s", ToJSON(st))
	}
}

// --- notifications --------------------------------------------------------------------------

func TestNotificationsComeFromEvents(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/reports.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Reports
promises:
  daily:
    says: The daily report is fresh.
    check: { fresh: { file: report.json, within: 1h } }
  band:
    says: The band holds.
    severity: high
    check: { fresh: { file: band.json, within: 1h } }
`,
	})
	pushed := make(chan *Obj, 20)
	svc.Notifier = func(p *Obj) int { pushed <- p; return 1 }
	t.Setenv("BENCH_NO_SUPERVISOR", "1")
	svc.Lab.Start()
	t.Cleanup(svc.Lab.Stop)

	svc.Lab.CheckDue() // both fail once: the daily is at risk, the high one pages at risk
	expireAll(svc)
	svc.Lab.CheckDue() // both fail again: broken by now
	waitFor := func(n int) []*Obj {
		var got []*Obj
		deadline := time.After(2 * time.Second)
		for len(got) < n {
			select {
			case p := <-pushed:
				got = append(got, p)
			case <-deadline:
				return got
			}
		}
		return got
	}
	got := waitFor(3)
	if len(got) != 3 {
		t.Fatalf("wanted 3 pushes, got %d: %s", len(got), ToJSON(got))
	}
	titles := map[string]int{}
	for _, p := range got {
		titles[p.Str("title")]++
	}
	if titles["Promise at risk"] != 1 || titles["Promise broken"] != 2 {
		t.Fatalf("titles %v", titles)
	}

	// An approval.asked event does not page twice: the gate sends its own push for it.
	svc.Lab.publish(newEvent(idDesk, "", "approval.asked", "agent", "t", "The agent asks.", O()))
	select {
	case p := <-pushed:
		t.Fatalf("approval.asked also pushed here: %s", ToJSON(p))
	case <-time.After(150 * time.Millisecond):
	}
}

// TestNotificationForChoosesWhatPages holds the push rules as a table: which event kinds wake
// the person, and which severity of at-risk promise is worth a push before it breaks.
func TestNotificationForChoosesWhatPages(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/reports.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Reports
`,
	})
	ev := func(kind, part, severity string) *Obj {
		data := O()
		if severity != "" {
			data.Set("severity", severity)
		}
		return newEvent(idDesk, part, kind, "supervisor", "t", "The summary.", data)
	}
	for _, c := range []struct {
		name string
		kind string
		part string
		sev  string
		want string
	}{
		{"a broken promise at any severity", "promise.broken", "web", "low", "Promise broken"},
		{"an at-risk promise at high", "promise.at_risk", "web", "high", "Promise at risk"},
		{"an at-risk promise at critical", "promise.at_risk", "web", "critical", "Promise at risk"},
		{"an at-risk promise at medium", "promise.at_risk", "web", "medium", ""},
		{"a part that stopped", "part.crashed", "web", "", "Part stopped"},
		{"a takeover that failed", "unit.takeover_failed", "", "", "Takeover failed"},
		{"an approval, which the gate notifies", "approval.asked", "", "", ""},
		{"a part that started", "part.started", "web", "", ""},
		{"a promise that recovered", "promise.recovered", "web", "", ""},
	} {
		msg := svc.Lab.notificationFor(ev(c.kind, c.part, c.sev))
		if c.want == "" {
			if msg != nil {
				t.Fatalf("%s pushed: %s", c.name, ToJSON(msg))
			}
			continue
		}
		if msg == nil || msg.Str("title") != c.want {
			t.Fatalf("%s: %s", c.name, ToJSON(msg))
		}
		if msg.Str("body") != "The summary." {
			t.Fatalf("%s body: %q", c.name, msg.Str("body"))
		}
		if !strings.Contains(msg.Str("tag"), c.kind) || !strings.Contains(msg.Str("tag"), idDesk) {
			t.Fatalf("%s tag: %q", c.name, msg.Str("tag"))
		}
		if msg.Str("url") != "/lab/units/reports" {
			t.Fatalf("%s url: %q", c.name, msg.Str("url"))
		}
	}
}

// --- the App proxy --------------------------------------------------------------------------
type seenRequest struct {
	path, query, host, cookie, forwarded, auth, ticket string
}

// appSite is an App unit whose part is a test server. It returns the service, server, unit
// slug, project dir and the requests the App saw.
func appSite(t *testing.T, upstream http.Handler) (*Service, *Server, string, string, *[]seenRequest) {
	t.Helper()
	var seen []seenRequest
	record := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, seenRequest{path: r.URL.Path, query: r.URL.RawQuery, host: r.Host,
			cookie: r.Header.Get("Cookie"), forwarded: r.Header.Get("X-Forwarded-Host"),
			auth: r.Header.Get("Authorization"), ticket: r.Header.Get("X-Bench-App-Ticket")})
		upstream.ServeHTTP(w, r)
	})
	app := httptest.NewServer(record)
	t.Cleanup(app.Close)
	u, _ := url.Parse(app.URL)
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/demo.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: app
stage: live
name: Demo
parts:
  web:
    kind: service
    run: do-run
    listen: ` + u.Host + `
open: { mode: embed, part: web, path: /dash, isolate: strict }
`,
	})
	s := NewServer(svc, AppRoot)
	return svc, s, "demo", dir, &seen
}

func doRequest(s *Server, method, target, host string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	req.Host = host
	if method == "POST" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestAppOpenGivesATicketForItsOwnOrigin(t *testing.T) {
	_, s, _, _, _ := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/demo/open", "localhost:4781", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	// The port the person reached Bench on is kept: an origin without it would send the
	// browser to port 80, where nothing is listening.
	if res.Str("origin") != "http://demo.apps.localhost:4781" || res.Str("ticket") == "" ||
		!strings.HasPrefix(res.Str("url"), "http://demo.apps.localhost:4781/dash?bench_app_ticket=") ||
		res.Str("isolate") != "strict" {
		t.Fatalf("%s", ToJSON(res))
	}
	// The ticket is not a Bench token: a caller that is not on this machine cannot use it.
	rec = doRequest(s, "GET", "http://bench.example:4781/api/v1/units", "bench.example:4781", nil,
		map[string]string{"Authorization": "Bearer " + res.Str("ticket")})
	if rec.Code != 401 {
		t.Fatalf("the App ticket opened the API: %d", rec.Code)
	}
}

// TestAppTicketNamesOneAppAndExpires holds the ticket's two limits directly: it opens the App
// it was made for and no other, and a ticket past its time is refused and dropped.
func TestAppTicketNamesOneAppAndExpires(t *testing.T) {
	svc := labService(t)
	live, err := newAppToken()
	if err != nil {
		t.Fatal(err)
	}
	svc.Lab.appMu.Lock()
	svc.Lab.appTickets[live] = &appTicket{slug: "demo", unitKey: "demo", expires: time.Now().Add(time.Hour)}
	svc.Lab.appMu.Unlock()
	if tk, ok := svc.Lab.appTicketFor(live, "demo"); !ok || tk.slug != "demo" {
		t.Fatalf("a live ticket for its App was refused")
	}
	if _, ok := svc.Lab.appTicketFor(live, "other"); ok {
		t.Fatalf("a ticket for demo opened other")
	}

	expired, err := newAppToken()
	if err != nil {
		t.Fatal(err)
	}
	svc.Lab.appMu.Lock()
	svc.Lab.appTickets[expired] = &appTicket{slug: "demo", unitKey: "demo", expires: time.Now().Add(-time.Second)}
	svc.Lab.appMu.Unlock()
	if _, ok := svc.Lab.appTicketFor(expired, "demo"); ok {
		t.Fatalf("an expired ticket was accepted")
	}
	svc.Lab.appMu.Lock()
	_, kept := svc.Lab.appTickets[expired]
	svc.Lab.appMu.Unlock()
	if kept {
		t.Fatalf("an expired ticket was kept")
	}
}

func TestAppProxyIsolatesOriginAndPassesCookies(t *testing.T) {
	_, s, _, _, seen := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "app_session=from-app; Path=/")
		fmt.Fprint(w, "app page")
	}))
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/demo/open", "localhost:4781", nil, nil)
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	ticket := res.Str("ticket")

	// A page request on the App origin: the ticket bootstraps a cookie and does not reach the
	// App; the App's own cookie passes through in both directions.
	rec = doRequest(s, "GET", "http://demo.apps.localhost:4781/dash?x=1&bench_app_ticket="+url.QueryEscape(ticket),
		"demo.apps.localhost:4781", nil, map[string]string{"Cookie": "app_session=abc"})
	if rec.Code != 200 || rec.Body.String() != "app page" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if len(*seen) != 1 {
		t.Fatalf("the App saw %d requests", len(*seen))
	}
	got := (*seen)[0]
	if got.path != "/dash" || got.query != "x=1" {
		t.Fatalf("the App saw %q?%q", got.path, got.query)
	}
	if !strings.Contains(got.cookie, "app_session=abc") || strings.Contains(got.cookie, benchAppCookie()) {
		t.Fatalf("cookies to the App: %q", got.cookie)
	}
	if got.forwarded != "demo.apps.localhost:4781" {
		t.Fatalf("forwarded host %q", got.forwarded)
	}
	setCookies := strings.Join(rec.Header().Values("Set-Cookie"), "; ")
	if !strings.Contains(setCookies, benchAppCookie()+"="+ticket) {
		t.Fatalf("the ticket cookie: %q", setCookies)
	}
	if !strings.Contains(setCookies, "app_session=from-app") {
		t.Fatalf("the App's cookie was dropped: %q", setCookies)
	}

	// A Bench API path on the App origin goes to the App, never to Bench's own routes.
	rec = doRequest(s, "GET", "http://demo.apps.localhost:4781/api/v1/units", "demo.apps.localhost:4781",
		nil, map[string]string{"Cookie": benchAppCookie() + "=" + ticket})
	if rec.Code != 200 || rec.Body.String() != "app page" {
		t.Fatalf("the App API path: %d %q", rec.Code, rec.Body.String())
	}
	// The ticket is Bench's, not the App's: it is stripped before the App sees the cookies.
	if strings.Contains((*seen)[1].cookie, benchAppCookie()) {
		t.Fatalf("the ticket cookie reached the App: %q", (*seen)[1].cookie)
	}
}

func TestAppProxyLiftsFramingBlocksForAnEmbeddedApp(t *testing.T) {
	// An App written to refuse framing (a common default) would otherwise never load in the
	// frame Bench opens it in. The proxy drops the blocks and keeps every other CSP rule.
	_, s, _, _, _ := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; img-src *")
		fmt.Fprint(w, "framed page")
	}))
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/demo/open", "localhost:4781", nil, nil)
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	ticket := res.Str("ticket")

	rec = doRequest(s, "GET", "http://demo.apps.localhost:4781/", "demo.apps.localhost:4781", nil,
		map[string]string{"Cookie": benchAppCookie() + "=" + ticket})
	if rec.Code != 200 || rec.Body.String() != "framed page" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if xfo := rec.Header().Get("X-Frame-Options"); xfo != "" {
		t.Fatalf("X-Frame-Options survived: %q", xfo)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "frame-ancestors") {
		t.Fatalf("frame-ancestors survived: %q", csp)
	}
	if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "img-src *") {
		t.Fatalf("the rest of the policy was lost: %q", csp)
	}
}

func TestAppProxyRefusesWithoutAValidTicket(t *testing.T) {
	_, s, _, _, seen := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for _, c := range []struct {
		what string
		head map[string]string
	}{
		{"nothing", nil},
		{"a made-up ticket", map[string]string{"Cookie": benchAppCookie() + "=not-a-ticket"}},
	} {
		rec := doRequest(s, "GET", "http://demo.apps.localhost:4781/", "demo.apps.localhost:4781", nil, c.head)
		if rec.Code != 401 {
			t.Fatalf("%s: %d", c.what, rec.Code)
		}
	}
	// A WebSocket with no ticket is refused here, not by Bench's own socket handler.
	rec := doRequest(s, "GET", "http://demo.apps.localhost:4781/socket", "demo.apps.localhost:4781",
		nil, map[string]string{"Upgrade": "websocket", "Connection": "Upgrade"})
	if rec.Code != 401 {
		t.Fatalf("an unticketed socket: %d %q", rec.Code, rec.Body.String())
	}
	if len(*seen) != 0 {
		t.Fatalf("the App was reached %d times without a ticket", len(*seen))
	}
}

func TestAppProxyCarriesAWebSocket(t *testing.T) {
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/socket" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		ctx := r.Context()
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if err := c.Write(ctx, typ, append([]byte("echo:"), data...)); err != nil {
				return
			}
		}
	})
	_, s, _, _, _ := appSite(t, upstream)
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/demo/open", "localhost:4781", nil, nil)
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	ticket := res.Str("ticket")

	// The front server forces the App origin, which is what a client's DNS does.
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "demo.apps.localhost"
		s.ServeHTTP(w, r)
	}))
	defer front.Close()
	wsURL := "ws" + strings.TrimPrefix(front.URL, "http") + "/socket"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {benchAppCookie() + "=" + ticket}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	if err := conn.Write(ctx, websocket.MessageText, []byte("hi")); err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(msg) != "echo:hi" {
		t.Fatalf("got %q", msg)
	}
}

func TestAppOpenRefusesWhatItCannotProxy(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/tab.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: app
stage: live
name: Tab
parts:
  web:
    kind: service
    run: do-run
    listen: 127.0.0.1:8123
open: { mode: browser, part: web }
`,
		".bench/units/far.yaml": `schema: bench/unit@1
id: 01JF3Q9A1B2C3D4E5F6G7H8J9B
kind: app
stage: live
name: Far
parts:
  web:
    kind: service
    run: do-run
    listen: 127.0.0.1:8124
    on: mac
open: { mode: embed, part: web }
`,
	})
	s := NewServer(svc, AppRoot)
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/tab/open", "localhost:4781", nil, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "browser mode") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// A part on another machine is refused by name, not silently proxied to a dead address.
	rec = doRequest(s, "POST", "http://localhost:4781/api/v1/units/far/open", "localhost:4781", nil, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "runs on mac") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// benchAppCookie is the demo App's own ticket cookie: each App has its own (lab_app_ports.go).
func benchAppCookie() string { return appCookieFor("demo") }

// --- the schema -----------------------------------------------------------------------------

func TestCheckKindsValidateAndPublish(t *testing.T) {
	good := `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Checks
promises:
  band:
    says: The band holds.
    check: { script: manager/checks/band.py, every: 5m }
  quiet:
    says: The log is quiet.
    check: { silence: { file: app.log, pattern: "ERROR|FATAL", within: 1h } }
  share:
    says: The share is in band.
    check: { metric: { run: "echo 42", min: 20, max: 80, within: 5m } }
  report:
    says: The report is fresh.
    check: { fresh: { file: state/report.json, within: 10m } }
`
	u, problems := ParseUnit("checks", []byte(good))
	if problemErrors(problems) != 0 {
		t.Fatalf("a good manifest: %s", ToJSON(problemObjs(problems)))
	}
	if len(u.Promises) != 4 {
		t.Fatalf("promises: %s", ToJSON(u.Raw))
	}

	bad := `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Bad
promises:
  both:
    says: Both ways.
    check: { metric: { run: "echo 1", url: "http://x", min: 1 } }
  no-bound:
    says: No bound.
    check: { metric: { run: "echo 1" } }
  no-window:
    says: No window.
    check: { silence: { file: app.log, pattern: "x" } }
  bad-pattern:
    says: Bad pattern.
    check: { silence: { file: app.log, pattern: "(", within: 1h } }
  outside:
    says: Outside.
    check: { script: "../elsewhere/x.py" }
`
	_, problems = ParseUnit("bad", []byte(bad))
	for _, want := range []string{"exactly one of run and url", "give min, max", "required", "not a valid regular expression",
		"inside the repository"} {
		found := false
		for _, p := range problems {
			if p.Level == "error" && strings.Contains(p.Message, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("no error says %q: %s", want, ToJSON(problemObjs(problems)))
		}
	}

	// The published schema types the bounds as numbers, so an agent's form or validator agrees
	// with the field table.
	raw := ToJSON(UnitJSONSchema())
	if !strings.Contains(string(raw), `"min":{"type":"number","description":"The lowest good value."}`) {
		t.Fatalf("the schema does not type min as a number")
	}
}

func TestAppProxyStreamsAsItArrives(t *testing.T) {
	_, s, _, _, _ := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "one\n")
		w.(http.Flusher).Flush()
		time.Sleep(600 * time.Millisecond)
		fmt.Fprint(w, "two\n")
	}))
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/demo/open", "localhost:4781", nil, nil)
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	ticket := res.Str("ticket")

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "demo.apps.localhost"
		s.ServeHTTP(w, r)
	}))
	defer front.Close()
	req, _ := http.NewRequest("GET", front.URL+"/stream", nil)
	req.AddCookie(&http.Cookie{Name: benchAppCookie(), Value: ticket})
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line, err := io.ReadAll(io.LimitReader(resp.Body, 4))
	if err != nil || string(line) != "one\n" {
		t.Fatalf("%q %v", line, err)
	}
	if waited := time.Since(start); waited > 400*time.Millisecond {
		t.Fatalf("the first chunk waited %s: the proxy buffered the stream", waited)
	}
}

// A person on this machine opens Bench at 127.0.0.1. Every *.localhost name resolves to
// loopback in the browser, but *.127.0.0.1 does not, so the App origin must say localhost or
// the frame is a DNS error. Any other host - a name, a LAN address - is kept as reached.
func TestAppOriginOnALoopbackAddressUsesLocalhost(t *testing.T) {
	cases := []struct{ slug, host, want string }{
		{"demo", "127.0.0.1:4781", "demo.apps.localhost:4781"},
		{"demo", "127.0.0.1", "demo.apps.localhost"},
		{"demo", "[::1]:4781", "demo.apps.localhost:4781"},
		{"demo", "localhost:4781", "demo.apps.localhost:4781"},
		{"demo", "bench.example.com", "demo.apps.bench.example.com"},
		{"demo", "192.168.1.9:4781", "demo.apps.192.168.1.9:4781"},
		{"", "127.0.0.1:4781", ""},
	}
	for _, c := range cases {
		if got := appOriginHost(c.slug, c.host); got != c.want {
			t.Errorf("appOriginHost(%q, %q) = %q, want %q", c.slug, c.host, got, c.want)
		}
	}
}

// The same rule reaches the answer the client acts on.
func TestOpenAppOriginFromLoopbackIsResolvable(t *testing.T) {
	_, s, _, _, _ := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := doRequest(s, "POST", "http://127.0.0.1:4781/api/v1/units/demo/open", "127.0.0.1:4781", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	res, _ := ParseJSON(rec.Body.String()).(*Obj)
	if got := res.Str("origin"); got != "http://demo.apps.localhost:4781" {
		t.Fatalf("origin = %q: a browser at 127.0.0.1 cannot resolve it", got)
	}
	if url := res.Str("url"); !strings.HasPrefix(url, "http://demo.apps.localhost:4781/") {
		t.Fatalf("url = %q", url)
	}
}

// A native client's frame asks for bench-app://<slug>/<path>; the client replays it through
// this route because <slug>.apps.<host> does not resolve on a phone over Tailscale. The App
// still gets its own path and query, and the Bench token and ticket stay behind.
func TestNativeAppFrameProxiesTheAppPath(t *testing.T) {
	_, s, slug, _, seen := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<p>the app</p>")
	}))
	rec := doRequest(s, "POST", "http://localhost:4781/api/v1/units/demo/open", "localhost:4781", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	open, _ := ParseJSON(rec.Body.String()).(*Obj)
	ticket := open.Str("ticket")

	rec = doRequest(s, "GET", "http://localhost:4781/api/v1/units/demo/app/assets/app.js?x=1", "localhost:4781", nil,
		map[string]string{"X-Bench-App-Ticket": ticket, "Authorization": "Bearer bench-token",
			"Cookie": appCookieName + "=" + ticket + "; app=own"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "the app") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := (*seen)[0]
	if got.path != "/assets/app.js" || got.query != "x=1" {
		t.Fatalf("the App saw %q?%s", got.path, got.query)
	}
	if got.auth != "" || got.ticket != "" || strings.Contains(got.cookie, appCookieName) {
		t.Fatalf("Bench's token or ticket reached the App: auth=%q ticket=%q cookie=%q", got.auth, got.ticket, got.cookie)
	}
	if !strings.Contains(got.cookie, "app=own") {
		t.Fatalf("the App's own cookie was dropped: %q", got.cookie)
	}
	if got.forwarded != "localhost:4781" {
		t.Fatalf("X-Forwarded-Host = %q", got.forwarded)
	}
	_ = slug
}

// The route is as strict as the App origin: the Bench token alone does not open an App, and
// a ticket for one App does not open another.
func TestNativeAppFrameNeedsTheAppsOwnTicket(t *testing.T) {
	_, s, _, _, _ := appSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := doRequest(s, "GET", "http://localhost:4781/api/v1/units/demo/app/", "localhost:4781", nil, nil)
	if rec.Code != 401 {
		t.Fatalf("no ticket: %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(s, "GET", "http://localhost:4781/api/v1/units/demo/app/", "localhost:4781", nil,
		map[string]string{"X-Bench-App-Ticket": "not-a-ticket"})
	if rec.Code != 401 {
		t.Fatalf("a made-up ticket: %d %s", rec.Code, rec.Body.String())
	}
}
