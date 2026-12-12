package bench

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// labEventsStream serves the live event stream. It is not a normal route because it owns the
// ResponseWriter for as long as the client stays connected.
//
// The protocol is plain Server-Sent Events with default "message" events, so a browser can
// read it with new EventSource(url) and nothing else. Each message carries an id line, which
// the browser sends back as Last-Event-ID on a reconnect; a client that fell behind can also
// ask for the events after its last id with ?since=<id>, and gets them replayed oldest first
// before the live feed begins.
func (s *Server) labEventsStream(w http.ResponseWriter, r *http.Request, auth *authInfo) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, r, O("error", "This server cannot stream"), 500)
		return
	}
	unit := r.URL.Query().Get("unit")
	kind := r.URL.Query().Get("kind")
	since := r.URL.Query().Get("since")
	if since == "" {
		since = r.Header.Get("Last-Event-ID")
	}

	// Subscribe before replay. An event that lands between the replay read and the live
	// feed would otherwise be lost; with the id check below it is sent once.
	ch, stop := s.Svc.Lab.Subscribe()
	defer stop()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-store")
	h.Set("Connection", "keep-alive")
	// Tell a reverse proxy in front of Bench (the tailnet one, in practice) not to buffer.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("retry: 5000\n: connected\n\n"))
	flusher.Flush()

	var ids []string
	if unit != "" {
		ids = s.Svc.Lab.unitIdentifiers(unit)
	}
	var lastID int64
	send := func(ev *Obj) bool {
		if !eventMatches(ev, ids, kind) {
			return true
		}
		if id := eventID(ev); id > 0 {
			if id <= lastID {
				return true
			}
			lastID = id
		}
		b := ToJSON(ev)
		var frame strings.Builder
		frame.WriteString("id: ")
		frame.WriteString(strconv.FormatInt(eventID(ev), 10))
		frame.WriteString("\ndata: ")
		frame.Write(b)
		frame.WriteString("\n\n")
		if _, err := w.Write([]byte(frame.String())); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if since != "" {
		page := s.Svc.Lab.Events(LabEventQuery{Since: since, Limit: 1000})
		list, _ := page.Get("events").([]any)
		// Newest first from the store; a stream replays in the order things happened.
		for i := len(list) - 1; i >= 0; i-- {
			ev, _ := list[i].(*Obj)
			if ev != nil && !send(ev) {
				return
			}
		}
	}

	keep := time.NewTicker(20 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Done:
			return
		case <-keep.C:
			// A comment keeps idle connections alive through proxies and phone radios.
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			if ev == nil || !send(ev) {
				return
			}
		}
	}
}

// eventMatches applies the stream's unit and kind filters. An empty filter takes everything.
func eventMatches(ev *Obj, ids []string, kind string) bool {
	if len(ids) > 0 && ev.Str("unit_id") != "" && !contains(ids, ev.Str("unit_id")) {
		return false
	}
	if kind == "" {
		return true
	}
	k := ev.Str("kind")
	for _, want := range strings.Split(kind, ",") {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		if want == k || (strings.HasSuffix(want, "*") && strings.HasPrefix(k, strings.TrimSuffix(want, "*"))) ||
			(strings.HasSuffix(want, ".") && strings.HasPrefix(k, want)) {
			return true
		}
	}
	return false
}

// eventID reads the numeric id from an event object, whether it came from SQLite as int64 or
// from JSON as float64.
func eventID(ev *Obj) int64 {
	switch v := ev.Get("id").(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return 0
}
