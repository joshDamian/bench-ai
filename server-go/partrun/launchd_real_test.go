//go:build darwin

package partrun

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The launchd runner against the real launchd of the user running the test. It loads real
// agents into gui/<uid>, so it runs only when BENCH_REAL_LAUNCHD=1, on a Mac, and cleans up
// every agent it made.
func TestRealLaunchdRunsRestartsAndStops(t *testing.T) {
	if os.Getenv("BENCH_REAL_LAUNCHD") != "1" {
		t.Skip("set BENCH_REAL_LAUNCHD=1 on a Mac to load real launchd agents")
	}
	root := t.TempDir()
	l := NewLaunchd()
	ctx := context.Background()
	s := &Spec{UnitKey: "k", UnitID: "u", Slug: "benchtest", Name: "svc", Kind: "service",
		Run: `echo started $$; exec sleep 300`, Root: root, Restart: "always", Fingerprint: "f1",
		Env: map[string]string{"BENCH_TEST_VAR": "hello"}}
	t.Cleanup(func() { l.Stop(context.Background(), s) })

	if st := l.Apply(ctx, s); st.Status == "unknown" {
		t.Fatalf("apply: %+v", st)
	}
	if _, err := os.Stat(l.PlistPath(s)); err != nil {
		t.Fatalf("no plist written: %v", err)
	}
	var first State
	waitReal(t, "the agent to run", func() bool { first = l.Status(ctx, s); return first.Status == "up" && first.Pid > 0 })
	waitReal(t, "its output in the log", func() bool {
		text, _ := l.Logs(ctx, s, 10, "")
		return strings.Contains(text, "started")
	})

	// KeepAlive: killing it makes launchd start it again with a new pid.
	if err := syscall.Kill(first.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitReal(t, "launchd to restart it", func() bool {
		st := l.Status(ctx, s)
		return st.Status == "up" && st.Pid > 0 && st.Pid != first.Pid
	})

	// Stop unloads it and removes the plist; the process ends.
	last := l.Status(ctx, s)
	if st := l.Stop(ctx, s); st.Status != "down" {
		t.Fatalf("stop: %+v", st)
	}
	if _, err := os.Stat(l.PlistPath(s)); !os.IsNotExist(err) {
		t.Fatalf("the plist is still there: %v", err)
	}
	waitReal(t, "the process to end", func() bool { return syscall.Kill(last.Pid, 0) != nil })
	if st := l.Status(ctx, s); st.Status == "up" {
		t.Fatalf("still up after stop: %+v", st)
	}
}

func TestRealLaunchdRunsASchedule(t *testing.T) {
	if os.Getenv("BENCH_REAL_LAUNCHD") != "1" {
		t.Skip("set BENCH_REAL_LAUNCHD=1 on a Mac to load real launchd agents")
	}
	root := t.TempDir()
	l := NewLaunchd()
	ctx := context.Background()
	s := &Spec{UnitKey: "k", UnitID: "u", Slug: "benchtest", Name: "tick", Kind: "schedule",
		Run: `date >> ` + root + `/ticks`, Root: root, Every: "1m", Fingerprint: "f1"}
	t.Cleanup(func() { l.Stop(context.Background(), s) })
	if st := l.Apply(ctx, s); st.Status == "unknown" {
		t.Fatalf("apply: %+v", st)
	}
	// A schedule runs once when loaded, then every minute.
	waitRealFor(t, 30*time.Second, "the first run", func() bool {
		b, _ := os.ReadFile(root + "/ticks")
		return strings.Count(string(b), "\n") >= 1
	})
	waitRealFor(t, 90*time.Second, "the second run a minute later", func() bool {
		b, _ := os.ReadFile(root + "/ticks")
		return strings.Count(string(b), "\n") >= 2
	})
}

func waitReal(t *testing.T, what string, ok func() bool) { waitRealFor(t, 20*time.Second, what, ok) }

func waitRealFor(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
