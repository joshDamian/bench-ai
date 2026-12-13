package partrun

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testNative(t *testing.T) *Native {
	t.Helper()
	n := NewNative(t.TempDir())
	n.MinBackoff, n.MaxBackoff, n.StopGrace, n.Poll = 100*time.Millisecond, 400*time.Millisecond, time.Second, 50*time.Millisecond
	t.Cleanup(func() {
		for _, p := range n.snapshot() {
			n.Stop(context.Background(), &p)
		}
	})
	return n
}

// snapshot is the specs this runner holds now, for cleanup.
func (n *Native) snapshot() []Spec {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []Spec
	for _, p := range n.parts {
		out = append(out, p.spec)
	}
	return out
}

func waitUntil(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func service(root, run, restart string) *Spec {
	return &Spec{UnitKey: "p/u.yaml", Slug: "unit", Name: "svc", Kind: "service", Run: run, Root: root,
		Restart: restart, Fingerprint: "f1"}
}

func lines(t *testing.T, path string) []string {
	raw, _ := os.ReadFile(path)
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// A service starts in its own process group, writes its output to its log, and Stop ends
// it and every process it started.
func TestNativeServiceRunsLogsAndStopKillsTheGroup(t *testing.T) {
	n := testNative(t)
	root := t.TempDir()
	// Two children in the background: Stop must reach them, not only the shell.
	s := service(root, `echo "hello from $PWD"; echo oops >&2; sleep 30 & sleep 30 & wait`, "always")
	got := n.Apply(context.Background(), s)
	if got.Status != "up" || got.Pid == 0 {
		t.Fatalf("apply: %+v", got)
	}
	pgid := got.Pid
	// The shell prints its folder with links resolved: on macOS the temp folder /var/... is
	// /private/var/..., so compare with the resolved path.
	realRoot, _ := filepath.EvalSymlinks(root)
	waitUntil(t, 3*time.Second, "the log", func() bool {
		text, _ := n.Logs(context.Background(), s, 10, "")
		return (strings.Contains(text, "hello from "+root) || strings.Contains(text, "hello from "+realRoot)) && strings.Contains(text, "oops")
	})
	if _, err := os.Stat(filepath.Join(n.Dir, s.UnitName()+".json")); err != nil {
		t.Fatalf("no pid file: %v", err)
	}
	if !groupAlive(pgid) {
		t.Fatal("the group is not running")
	}
	stopped := n.Stop(context.Background(), s)
	if stopped.Status != "down" {
		t.Fatalf("stop: %+v", stopped)
	}
	if groupAlive(pgid) {
		t.Fatal("a process of the part's group is still running after Stop")
	}
	if _, err := os.Stat(filepath.Join(n.Dir, s.UnitName()+".json")); !os.IsNotExist(err) {
		t.Fatalf("the pid file is still there after Stop: %v", err)
	}
	if st := n.Status(context.Background(), s); st.Status != "down" {
		t.Fatalf("status after stop: %+v", st)
	}
}

// A service that fails is started again after 100ms, 200ms, 400ms, 400ms: the wait doubles up
// to the ceiling. Its last exit code is reported.
func TestNativeRestartsWithBackoff(t *testing.T) {
	n := testNative(t)
	root := t.TempDir()
	starts := filepath.Join(root, "starts")
	s := service(root, `date +%s.%N >> starts; exit 3`, "on-failure")
	n.Apply(context.Background(), s)
	waitUntil(t, 5*time.Second, "five starts", func() bool { return len(lines(t, starts)) >= 5 })
	n.Stop(context.Background(), s)
	var at []float64
	for _, l := range lines(t, starts) {
		v, err := strconv.ParseFloat(l, 64)
		if err != nil {
			t.Fatalf("bad line %q", l)
		}
		at = append(at, v)
	}
	want := []float64{0.1, 0.2, 0.4, 0.4}
	for i, w := range want {
		gap := at[i+1] - at[i]
		if gap < w*0.9 || gap > w+0.35 {
			t.Fatalf("gap %d is %.3fs, want about %.1fs (all: %v)", i, gap, w, at)
		}
	}

	// The state says how it ended and that it will start again.
	s2 := service(root, `exit 4`, "on-failure")
	s2.Name = "svc2"
	n.Apply(context.Background(), s2)
	waitUntil(t, 3*time.Second, "an exit", func() bool {
		st := n.Status(context.Background(), s2)
		return st.Status == "down" && st.LastExit != nil && *st.LastExit == 4 && strings.Contains(st.Detail, "Starting again")
	})
}

func TestNativeRestartPolicies(t *testing.T) {
	n := testNative(t)
	root := t.TempDir()
	cases := []struct {
		name, run, restart string
		many               bool
	}{
		{"never", `echo x >> never; exit 1`, "never", false},
		{"clean", `echo x >> clean; exit 0`, "on-failure", false},
		{"always", `echo x >> always; exit 0`, "always", true},
	}
	for _, c := range cases {
		s := service(root, c.run, c.restart)
		s.Name = c.name
		n.Apply(context.Background(), s)
	}
	time.Sleep(700 * time.Millisecond)
	for _, c := range cases {
		got := len(lines(t, filepath.Join(root, c.name)))
		if c.many && got < 2 {
			t.Fatalf("%s: started %d times, want it started again", c.name, got)
		}
		if !c.many && got != 1 {
			t.Fatalf("%s: started %d times, want once", c.name, got)
		}
	}
}

// When the host restarts, a new runner on the same folder takes the live process back
// instead of starting a second one, and still restarts it by policy when it dies.
func TestNativeTakesBackALiveProcessAfterARestart(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	first := NewNative(dir)
	first.Poll = 50 * time.Millisecond
	s := service(root, `echo start >> starts; exec sleep 30`, "always")
	up := first.Apply(context.Background(), s)
	if up.Status != "up" {
		t.Fatalf("apply: %+v", up)
	}
	pid := up.Pid
	waitUntil(t, 3*time.Second, "the first start", func() bool { return len(lines(t, filepath.Join(root, "starts"))) == 1 })
	first.Close() // the host goes away; the process does not

	second := NewNative(dir)
	second.MinBackoff, second.MaxBackoff, second.Poll = 100*time.Millisecond, 400*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { second.Stop(context.Background(), s) })
	got := second.Status(context.Background(), s)
	if got.Status != "up" || got.Pid != pid || !strings.Contains(got.Detail, "taken back") {
		t.Fatalf("after restart: %+v, want the same process %d taken back", got, pid)
	}
	if n := len(lines(t, filepath.Join(root, "starts"))); n != 1 {
		t.Fatalf("the part was started %d times, want once", n)
	}
	// The taken-back process dies; the runner sees it and starts the part again.
	signalGroup(pid, true)
	waitUntil(t, 3*time.Second, "a new process", func() bool {
		st := second.Status(context.Background(), s)
		return st.Status == "up" && st.Pid != pid && st.Pid != 0
	})
	// The new shell writes its line a moment after it is up.
	waitUntil(t, 3*time.Second, "the second start", func() bool { return len(lines(t, filepath.Join(root, "starts"))) >= 2 })
	if n := len(lines(t, filepath.Join(root, "starts"))); n != 2 {
		t.Fatalf("the part was started %d times, want twice", n)
	}
}

// A schedule never runs twice at once: a tick that finds the last run going is skipped.
func TestNativeScheduleDoesNotOverlap(t *testing.T) {
	n := testNative(t)
	root := t.TempDir()
	s := &Spec{Slug: "unit", Name: "tick", Kind: "schedule", Every: "1s", Root: root, Fingerprint: "f",
		Run: `if [ -e lock ]; then echo OVERLAP >> runs; fi; touch lock; echo run >> runs; sleep 1.6; rm -f lock`}
	got := n.Apply(context.Background(), s)
	if got.Status != "up" {
		t.Fatalf("apply: %+v", got)
	}
	time.Sleep(4300 * time.Millisecond)
	st := n.Status(context.Background(), s)
	n.Stop(context.Background(), s)
	runs := lines(t, filepath.Join(root, "runs"))
	for _, l := range runs {
		if l == "OVERLAP" {
			t.Fatalf("two runs overlapped: %v", runs)
		}
	}
	if len(runs) < 2 || len(runs) > 3 {
		t.Fatalf("runs = %v, want 2 or 3 in 4.3s of 1.6s runs on a 1s schedule", runs)
	}
	if !strings.Contains(st.Detail, "skipped") {
		t.Fatalf("the state does not say a run was skipped: %+v", st)
	}
}

// A run that outlives its timeout is stopped, and the state says so.
func TestNativeScheduleTimeout(t *testing.T) {
	n := testNative(t)
	root := t.TempDir()
	s := &Spec{Slug: "unit", Name: "slow", Kind: "schedule", Every: "1h", Timeout: "1s", Root: root, Fingerprint: "f",
		Run: `echo begin >> runs; exec sleep 20`}
	n.Apply(context.Background(), s)
	waitUntil(t, 4*time.Second, "the timeout", func() bool {
		st := n.Status(context.Background(), s)
		return st.LastExit != nil && st.Pid == 0 && strings.Contains(st.Detail, "timeout")
	})
	st := n.Status(context.Background(), s)
	if *st.LastExit != 128+15 {
		t.Fatalf("last exit %d, want 143 (SIGTERM)", *st.LastExit)
	}
}

func TestNativeMissingFolderIsSaid(t *testing.T) {
	n := testNative(t)
	s := service("/no/such/folder", "true", "never")
	got := n.Apply(context.Background(), s)
	if got.Status != "down" || !strings.Contains(got.Detail, "not on this machine") {
		t.Fatalf("got %+v", got)
	}
}

func TestNextBackoff(t *testing.T) {
	min, max := time.Second, 60*time.Second
	var seq []time.Duration
	last := time.Duration(0)
	for i := 0; i < 8; i++ {
		last = NextBackoff(last, 0, min, max)
		seq = append(seq, last)
	}
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60}
	for i, w := range want {
		if seq[i] != w*time.Second {
			t.Fatalf("backoff %v, want %v", seq, want)
		}
	}
	if got := NextBackoff(60*time.Second, 2*time.Minute, min, max); got != min {
		t.Fatalf("a long run should reset the wait, got %v", got)
	}
}

func TestCronNext(t *testing.T) {
	loc := time.UTC
	at := time.Date(2026, 12, 13, 10, 7, 30, 0, loc) // a Sunday
	cases := []struct{ expr, want string }{
		{"*/15 * * * *", "2026-12-13T10:15"},
		{"0 9 * * 1-5", "2026-12-14T09:00"},
		{"30 6 1 * *", "2027-01-01T06:30"},
		{"0 0 * * 0", "2026-12-20T00:00"},
		{"0 12 15 * 3", "2026-12-15T12:00"}, // the 15th or a Wednesday, whichever is first
		{"5 10 * * *", "2026-12-14T10:05"},
	}
	for _, c := range cases {
		cr, err := ParseCron(c.expr)
		if err != nil {
			t.Fatalf("%s: %v", c.expr, err)
		}
		if got := cr.Next(at).Format("2006-01-02T15:04"); got != c.want {
			t.Fatalf("%s: next %s, want %s", c.expr, got, c.want)
		}
	}
	if _, err := ParseCron("61 * * * *"); err == nil {
		t.Fatal("a minute of 61 was accepted")
	}
}

func TestChooseRunner(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	cases := []struct {
		goos, want string
		probe      func() bool
		out        string
	}{
		{"linux", "", yes, "systemd"},
		{"linux", "", no, "native"},
		{"darwin", "", yes, "launchd"},
		{"freebsd", "", yes, "native"},
		{"linux", "native", yes, "native"},
		{"darwin", "native", no, "native"},
	}
	for _, c := range cases {
		if got := Choose(c.goos, c.want, c.probe); got != c.out {
			t.Fatalf("Choose(%s,%q) = %s, want %s", c.goos, c.want, got, c.out)
		}
	}
}

// A job that is still running when its host restarts is taken back, and when it ends, how it
// ended is read from the file it writes, though it is no longer the runner's child.
func TestNativeJobEndsOnceAndIsReadAfterARestart(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	s := &Spec{Slug: "rec", Name: "record", Kind: "job", Root: root, Run: "echo ran >> runs.txt; sleep 0.6; echo bye; exit 7",
		Fingerprint: "f1", Applied: "a1"}
	ctx := context.Background()
	n := NewNative(dir)
	n.Poll = 50 * time.Millisecond
	if st := n.Apply(ctx, s); st.Status != "up" {
		t.Fatalf("apply %+v", st)
	}
	n.Close() // the host exits; the job keeps running

	again := NewNative(dir)
	again.Poll = 50 * time.Millisecond
	defer again.Close()
	if st := again.Status(ctx, s); st.Status != "up" || !strings.Contains(st.Detail, "taken back") {
		t.Fatalf("after the restart %+v", st)
	}
	var st State
	for i := 0; i < 60; i++ {
		st = again.Status(ctx, s)
		if st.Status != "up" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Status != "failed" || st.LastExit == nil || *st.LastExit != 7 {
		t.Fatalf("the job's end after a restart %+v", st)
	}
	if logs, _ := again.Logs(ctx, s, 50, ""); !strings.Contains(logs, "bye") {
		t.Fatalf("logs %q", logs)
	}
	// A spec for another run of the job is not that record: it has not started.
	other := *s
	other.Applied = "a2"
	fresh := NewNative(dir)
	defer fresh.Close()
	if st := fresh.Status(ctx, &other); st.Status != "down" {
		t.Fatalf("another run's state %+v", st)
	}
	b, _ := os.ReadFile(filepath.Join(root, "runs.txt"))
	if strings.Count(string(b), "\n") != 1 {
		t.Fatalf("the job ran %d times", strings.Count(string(b), "\n"))
	}
}
