package tunnel

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// pairLink joins two muxes in memory, as the worker link would. onOpen is the far side's
// answer to a tunnel_open.
type pairLink struct {
	peer   **Mux
	onOpen func(id uint32, msg map[string]any)
}

func (l pairLink) Text(raw []byte) error {
	var msg map[string]any
	json.Unmarshal(raw, &msg)
	id, _ := msg["id"].(float64)
	if msg["type"] == "tunnel_open" {
		go l.onOpen(uint32(id), msg)
		return nil
	}
	n, _ := msg["n"].(float64)
	e, _ := msg["error"].(string)
	t, _ := msg["type"].(string)
	(*l.peer).HandleControl(t, uint32(id), int64(n), e)
	return nil
}

func (l pairLink) Binary(frame []byte) error {
	(*l.peer).HandleBinary(append([]byte(nil), frame...))
	return nil
}

// TestTheWindowHoldsAWriterUntilTheReaderTakesTheBytes: a reader that does not read stops its
// own writer at the window, nothing is lost, and the far side's close arrives after its data.
func TestTheWindowHoldsAWriterUntilTheReaderTakesTheBytes(t *testing.T) {
	var server, worker *Mux
	app, appSide := net.Pipe() // app is the App's end; the test reads it, or does not
	worker = NewMux(pairLink{peer: &server})
	server = NewMux(pairLink{peer: &worker, onOpen: func(id uint32, msg map[string]any) {
		if msg["address"] != "127.0.0.1:1" {
			worker.Refuse(id, "not that address")
			return
		}
		worker.Accept(id, appSide)
	}})
	defer server.Close()
	defer worker.Close()

	if _, err := server.Dial(nil, map[string]any{"address": "10.0.0.1:1"}, "a", "b"); err == nil {
		t.Fatal("a refused tunnel opened")
	} else {
		var r *RefusedError
		if !errors.As(err, &r) || r.Msg != "not that address" {
			t.Fatalf("refused with %v", err)
		}
	}

	c, err := server.Dial(nil, map[string]any{"address": "127.0.0.1:1"}, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("0123456789abcdef"), (1<<20)/16) // 1 MB
	wrote := make(chan error, 1)
	go func() { _, err := c.Write(payload); wrote <- err }()
	select {
	case err := <-wrote:
		t.Fatalf("1 MB was taken with nobody reading (err %v): the window did not hold", err)
	case <-time.After(300 * time.Millisecond):
	}

	// The App reads now: every byte arrives, in order, and the writer finishes.
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(app, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("the bytes changed on the way")
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}

	// The App answers and closes at once: the answer is not overtaken by the close.
	go func() { app.Write([]byte("bye")); app.Close() }()
	back, err := io.ReadAll(c)
	if err != nil || string(back) != "bye" {
		t.Fatalf("%q %v", back, err)
	}
	if n := server.Open(); n != 0 {
		t.Fatalf("%d tunnels left open on the server", n)
	}
}

// TestALinkThatEndsFailsItsTunnels: a reader and a writer waiting on a tunnel both get
// ErrLinkGone when the link closes.
func TestALinkThatEndsFailsItsTunnels(t *testing.T) {
	var server, worker *Mux
	_, appSide := net.Pipe()
	worker = NewMux(pairLink{peer: &server})
	server = NewMux(pairLink{peer: &worker, onOpen: func(id uint32, msg map[string]any) { worker.Accept(id, appSide) }})
	defer worker.Close()
	c, err := server.Dial(nil, map[string]any{}, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1)
	go func() { _, err := c.Read(make([]byte, 10)); read <- err }()
	time.Sleep(50 * time.Millisecond)
	server.Close()
	select {
	case err := <-read:
		if !errors.Is(err, ErrLinkGone) {
			t.Fatalf("read ended with %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the read did not end")
	}
	if _, err := c.Write([]byte("x")); !errors.Is(err, ErrLinkGone) {
		t.Fatalf("write after the link ended: %v", err)
	}
	if _, err := server.Dial(nil, nil, "a", "b"); !errors.Is(err, ErrLinkGone) {
		t.Fatalf("dial after the link ended: %v", err)
	}
}

// TestADeadlineEndsAWaitingRead keeps the net.Conn contract the HTTP transport relies on.
func TestADeadlineEndsAWaitingRead(t *testing.T) {
	var server, worker *Mux
	_, appSide := net.Pipe()
	worker = NewMux(pairLink{peer: &server})
	server = NewMux(pairLink{peer: &worker, onOpen: func(id uint32, msg map[string]any) { worker.Accept(id, appSide) }})
	defer server.Close()
	defer worker.Close()
	c, err := server.Dial(nil, nil, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	start := time.Now()
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read ended with %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("the deadline was not kept")
	}
}
