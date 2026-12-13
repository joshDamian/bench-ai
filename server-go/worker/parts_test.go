package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bench/server-go/partrun"
)

// fakeRunner records what the supervisor asks of it.
type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	up    map[string]bool
}

func (f *fakeRunner) Name() string { return "fake" }
func (f *fakeRunner) Apply(_ context.Context, s *partrun.Spec) partrun.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "apply "+s.Name+" "+s.Fingerprint+s.Applied)
	f.up[s.Name] = true
	return partrun.State{Status: "up"}
}
func (f *fakeRunner) Stop(_ context.Context, s *partrun.Spec) partrun.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "stop "+s.Name)
	f.up[s.Name] = false
	return partrun.State{Status: "down"}
}
func (f *fakeRunner) Status(_ context.Context, s *partrun.Spec) partrun.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.up[s.Name] {
		return partrun.State{Status: "up", Pid: 42}
	}
	return partrun.State{Status: "down", Detail: "stopped"}
}
func (f *fakeRunner) Logs(context.Context, *partrun.Spec, int, string) (string, error) {
	return "the log", nil
}

func list(parts ...map[string]any) []any {
	out := []any{}
	for _, p := range parts {
		out = append(out, p)
	}
	return out
}

func spec(name, fp, applied string) map[string]any {
	return map[string]any{"unit_key": "u1", "slug": "farm", "name": name, "kind": "service", "run": "true",
		"fingerprint": fp, "applied": applied}
}

func TestPartsAppliesOnlyWhatChangedAndStopsWhatLeft(t *testing.T) {
	f := &fakeRunner{up: map[string]bool{}}
	p := newPartsWith(f)
	var sent []map[string]any
	p.attach(func(v any) error { sent = append(sent, v.(map[string]any)); return nil })
	ctx := context.Background()

	p.Apply(ctx, list(spec("a", "f1", ""), spec("b", "f1", "")), nil)
	p.Apply(ctx, list(spec("a", "f1", ""), spec("b", "f1", "")), nil)   // the same list: nothing new
	p.Apply(ctx, list(spec("a", "f2", ""), spec("b", "f1", "t2")), nil) // a changed fingerprint, a new applied
	p.Apply(ctx, list(spec("a", "f2", "")), nil)                        // b left the list

	got := strings.Join(f.calls, "; ")
	for _, want := range []string{"apply a f1", "apply b f1", "apply a f2", "apply b f1t2", "stop b"} {
		if !strings.Contains(got, want) {
			t.Fatalf("calls %q lack %q", got, want)
		}
	}
	if n := strings.Count(got, "apply a f1"); n != 1 {
		t.Fatalf("the unchanged part was applied %d times: %q", n, got)
	}
	last := sent[len(sent)-1]
	if last["type"] != "part_state" || len(last["parts"].([]any)) != 1 {
		t.Fatalf("last report %v", last)
	}
	item := last["parts"].([]any)[0].(map[string]any)
	if item["part"] != "a" || item["status"] != "up" || item["pid"] != 42 || item["runner"] != "fake" {
		t.Fatalf("report item %v", item)
	}
}

func TestPartsRunsAnUpCheckAndAnswersLogs(t *testing.T) {
	f := &fakeRunner{up: map[string]bool{}}
	p := newPartsWith(f)
	var sent []map[string]any
	p.attach(func(v any) error { sent = append(sent, v.(map[string]any)); return nil })
	ctx := context.Background()
	p.Apply(ctx, list(spec("a", "f1", "")), []any{map[string]any{"unit_key": "u1", "promise": "alive", "kind": "up",
		"arg": map[string]any{"part": "a"}, "part": "a", "every": "1m"}})
	sent = nil
	now := timeNowForTest()
	p.RunDueChecks(ctx, now)
	p.RunDueChecks(ctx, now) // not due again within its minute
	if len(sent) != 1 || sent[0]["type"] != "check_result" {
		t.Fatalf("sent %v", sent)
	}
	r := sent[0]["results"].([]any)[0].(map[string]any)["result"].(partrun.Result)
	if r.Status != "ok" {
		t.Fatalf("up check %+v", r)
	}
	if text, errText := p.Logs(ctx, "u1", "a", 10, ""); text != "the log" || errText != "" {
		t.Fatalf("logs %q %q", text, errText)
	}
	if _, errText := p.Logs(ctx, "u1", "nope", 10, ""); errText == "" {
		t.Fatal("a log of an unknown part did not say so")
	}
}

func timeNowForTest() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) }

// A job placed on this worker runs once per run the server asks for, also across a restart of
// the worker: the server sends the same list again, and the job must not run a second time.
func TestPartsRunAJobOnceAcrossAWorkerRestart(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	runs := filepath.Join(root, "runs.txt")
	job := func(applied string) []any {
		return list(map[string]any{"unit_key": "u1", "slug": "rec", "name": "record", "kind": "job",
			"run": "echo ran >> runs.txt", "root": root, "fingerprint": "f1", "applied": applied})
	}
	count := func() int {
		b, _ := os.ReadFile(runs)
		return strings.Count(string(b), "\n")
	}
	wait := func(n int) {
		t.Helper()
		for i := 0; i < 100 && count() < n; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	ctx := context.Background()
	p := NewParts("native", dir)
	p.Apply(ctx, job("a1"), nil)
	wait(1)
	p.Apply(ctx, job("a1"), nil)
	time.Sleep(200 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("the job ran %d times, want 1", n)
	}
	if st := p.runner.Status(ctx, &partrun.Spec{Slug: "rec", Name: "record", Kind: "job", Fingerprint: "f1", Applied: "a1"}); st.Status != "done" {
		t.Fatalf("job state %+v", st)
	}
	p.runner.(*partrun.Native).Close()

	// The worker restarts: a new supervisor on the same folder gets the same list.
	again := NewParts("native", dir)
	again.Apply(ctx, job("a1"), nil)
	time.Sleep(300 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("the job ran %d times after a worker restart, want 1", n)
	}
	// The server asks for another run (a person's start): it runs again.
	again.Apply(ctx, job("a2"), nil)
	wait(2)
	if n := count(); n != 2 {
		t.Fatalf("the job ran %d times after a new run was asked for, want 2", n)
	}
	again.runner.(*partrun.Native).Close()
}
