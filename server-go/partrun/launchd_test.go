package partrun

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "write the golden files again")

// The plist for each shape of part is held to a golden file, on any machine.
func TestLaunchdPlistGolden(t *testing.T) {
	root := "/Users/me/lab/farm"
	cases := []struct {
		file string
		spec Spec
	}{
		{"service-always", Spec{Slug: "farm", Name: "worker", Kind: "service", Run: "node farm.mjs", Root: root, Restart: "always"}},
		{"service-on-failure", Spec{Slug: "farm", Name: "worker", Kind: "service", Run: "node farm.mjs", Root: root}},
		{"service-never", Spec{Slug: "farm", Name: "worker", Kind: "service", Run: "node farm.mjs", Root: root, Restart: "never"}},
		{"every", Spec{Slug: "farm", Name: "sweep", Kind: "schedule", Run: "python3 sweep.py", Root: root, Every: "15m"}},
		{"cron", Spec{Slug: "farm", Name: "report", Kind: "schedule", Run: "./report.sh", Root: root, Cron: "30 9 * * 1-5"}},
		{"cron-day-or-weekday", Spec{Slug: "farm", Name: "monthly", Kind: "schedule", Run: "./close.sh", Root: root, Cron: "0 6 1 * 0"}},
		{"env", Spec{Slug: "farm", Name: "worker", Kind: "service", Run: `echo "a & b" <x>`, Root: root, Restart: "always",
			Env: map[string]string{"MODE": "live", "BENCH_UNIT": "farm", "PATH": "/opt/homebrew/bin:/usr/bin:/bin"}}},
	}
	for _, c := range cases {
		got, err := Plist(&c.spec, "/Users/me", "/usr/local/bin:/usr/bin:/bin")
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		path := filepath.Join("testdata", "launchd", c.file+".plist")
		if *update {
			os.MkdirAll(filepath.Dir(path), 0o755)
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v (run with -update to write it)", c.file, err)
		}
		if string(got) != string(want) {
			t.Fatalf("%s: the plist changed.\n--- got\n%s\n--- want\n%s", c.file, got, want)
		}
	}
}

func TestLaunchdCalendar(t *testing.T) {
	cal, err := LaunchdCalendar("*/20 9,17 * * *")
	if err != nil {
		t.Fatal(err)
	}
	if len(cal) != 6 {
		t.Fatalf("%d entries, want 3 minutes x 2 hours: %v", len(cal), cal)
	}
	if _, err := LaunchdCalendar("* * * * *"); err != nil {
		t.Fatalf("every minute: %v", err)
	}
	if _, err := LaunchdCalendar("*/1 */1 * * *"); err == nil {
		t.Fatal("60 x 24 entries were accepted")
	}
	if _, err := Plist(&Spec{Slug: "a", Name: "b", Kind: "schedule", Run: "x", Cron: "bad"}, "/h", ""); err == nil {
		t.Fatal("a bad cron made a plist")
	}
}

// fakeLaunchctl records each call, and answers print from what it holds.
type fakeLaunchctl struct {
	calls  []string
	loaded map[string]bool
	print  string
}

func (f *fakeLaunchctl) Run(ctx context.Context, args ...string) (string, string, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	switch args[0] {
	case "bootstrap":
		label := strings.TrimSuffix(filepath.Base(args[2]), ".plist")
		f.loaded[args[1]+"/"+label] = true
	case "bootout":
		if !f.loaded[args[1]] {
			return "", "Boot-out failed: 3: No such process", fmt.Errorf("exit status 3")
		}
		delete(f.loaded, args[1])
	case "print":
		if !f.loaded[args[1]] {
			return "", "Could not find service \"x\" in domain for port", fmt.Errorf("exit status 113")
		}
		return f.print, "", nil
	}
	return "", "", nil
}

// Apply writes the plist, takes out any old job, loads the new one into gui/<uid> and reads
// its state; Stop boots it out and removes the plist.
func TestLaunchdBootstrapAndBootout(t *testing.T) {
	home := t.TempDir()
	fake := &fakeLaunchctl{loaded: map[string]bool{}, print: "gui/501/bench.farm.worker = {\n\tstate = running\n\tpid = 4242\n\tlast exit code = 0\n}\n"}
	l := &Launchd{Home: home, UID: 501, Ctl: fake, Path: "/usr/bin:/bin"}
	s := &Spec{Slug: "farm", Name: "worker", Kind: "service", Run: "node farm.mjs", Root: "/tmp", Restart: "always"}
	got := l.Apply(context.Background(), s)
	plist := filepath.Join(home, "Library", "LaunchAgents", "bench.farm.worker.plist")
	want := []string{
		"bootout gui/501/bench.farm.worker",
		"bootstrap gui/501 " + plist,
		"print gui/501/bench.farm.worker",
	}
	if strings.Join(fake.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(fake.calls, "\n"), strings.Join(want, "\n"))
	}
	if got.Status != "up" || got.Pid != 4242 {
		t.Fatalf("state %+v", got)
	}
	body, err := os.ReadFile(plist)
	if err != nil || !strings.Contains(string(body), "<string>bench.farm.worker</string>") {
		t.Fatalf("plist: %v %s", err, body)
	}
	if fi, err := os.Stat(filepath.Join(home, "Library", "Logs", "Bench")); err != nil || !fi.IsDir() {
		t.Fatalf("no log folder: %v", err)
	}

	// A job that exited shows as down with its code.
	fake.print = "gui/501/bench.farm.worker = {\n\tstate = not running\n\tlast exit code = 1\n}\n"
	if st := l.Status(context.Background(), s); st.Status != "down" || st.LastExit == nil || *st.LastExit != 1 {
		t.Fatalf("state %+v", st)
	}

	fake.calls = nil
	if st := l.Stop(context.Background(), s); st.Status != "down" {
		t.Fatalf("stop %+v", st)
	}
	if strings.Join(fake.calls, "\n") != "bootout gui/501/bench.farm.worker" {
		t.Fatalf("stop calls %v", fake.calls)
	}
	if _, err := os.Stat(plist); !os.IsNotExist(err) {
		t.Fatalf("the plist is still there: %v", err)
	}
	if st := l.Status(context.Background(), s); st.Status != "down" {
		t.Fatalf("after stop %+v", st)
	}
}

func TestLaunchdBootstrapErrorIsSaid(t *testing.T) {
	home := t.TempDir()
	l := &Launchd{Home: home, UID: 501, Ctl: failingLaunchctl{}}
	got := l.Apply(context.Background(), &Spec{Slug: "a", Name: "b", Kind: "service", Run: "x"})
	if got.Status != "unknown" || !strings.Contains(got.Detail, "Bootstrap failed: 5") {
		t.Fatalf("got %+v", got)
	}
}

type failingLaunchctl struct{}

func (failingLaunchctl) Run(ctx context.Context, args ...string) (string, string, error) {
	if args[0] == "bootstrap" {
		return "", "Bootstrap failed: 5: Input/output error\n", fmt.Errorf("exit status 5")
	}
	return "", "", nil
}

// A job is one run when it is loaded and is never kept alive; launchctl print says how it ended.
func TestLaunchdJobRunsOnceAndSaysHowItEnded(t *testing.T) {
	spec := &Spec{Slug: "rec", Name: "record", Kind: "job", Run: "./record.sh", Root: "/Users/me/lab/rec"}
	body, err := Plist(spec, "/Users/me", "")
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "<key>RunAtLoad</key>\n\t<true/>") || !strings.Contains(text, "<key>KeepAlive</key>\n\t<false/>") ||
		strings.Contains(text, "StartInterval") || strings.Contains(text, "ThrottleInterval") {
		t.Fatalf("job plist:\n%s", text)
	}
	fake := &fakeLaunchctl{loaded: map[string]bool{}, print: "gui/501/bench.rec.record = {\n\tstate = running\n\tpid = 77\n}\n"}
	l := &Launchd{Home: t.TempDir(), UID: 501, Ctl: fake}
	ctx := context.Background()
	if st := l.Apply(ctx, spec); st.Status != "up" || st.Pid != 77 {
		t.Fatalf("running job %+v", st)
	}
	fake.print = "gui/501/bench.rec.record = {\n\tstate = not running\n\tlast exit code = 0\n}\n"
	if st := l.Status(ctx, spec); st.Status != "done" {
		t.Fatalf("job that ended well %+v", st)
	}
	fake.print = "gui/501/bench.rec.record = {\n\tstate = not running\n\tlast exit code = 2\n}\n"
	if st := l.Status(ctx, spec); st.Status != "failed" || st.LastExit == nil || *st.LastExit != 2 {
		t.Fatalf("job that failed %+v", st)
	}
}

// launchd has no limit on how long a run takes: a job looked at past its timeout is booted out
// and has failed, and stays failed after launchd lets go of it.
func TestLaunchdJobPastItsTimeoutIsStoppedAndFails(t *testing.T) {
	spec := &Spec{Slug: "rec", Name: "record", Kind: "job", Run: "./record.sh", Root: "/Users/me/lab/rec", Timeout: "10m"}
	fake := &fakeLaunchctl{loaded: map[string]bool{}, print: "gui/501/bench.rec.record = {\n\tstate = running\n\tpid = 77\n}\n"}
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	l := &Launchd{Home: t.TempDir(), UID: 501, Ctl: fake, Now: func() time.Time { return now }}
	ctx := context.Background()
	if st := l.Apply(ctx, spec); st.Status != "up" {
		t.Fatalf("apply %+v", st)
	}
	now = now.Add(9 * time.Minute)
	if st := l.Status(ctx, spec); st.Status != "up" {
		t.Fatalf("within its timeout %+v", st)
	}
	before := len(fake.calls)
	now = now.Add(2 * time.Minute)
	st := l.Status(ctx, spec)
	if st.Status != "failed" || !strings.Contains(st.Detail, "Timed out after 10m") {
		t.Fatalf("past its timeout %+v", st)
	}
	booted := false
	for _, c := range fake.calls[before:] {
		if c == "bootout gui/501/bench.rec.record" {
			booted = true
		}
	}
	if !booted || fake.loaded["gui/501/bench.rec.record"] {
		t.Fatalf("the job was not booted out: %v", fake.calls[before:])
	}
	if st := l.Status(ctx, spec); st.Status != "failed" || !strings.Contains(st.Detail, "Timed out after 10m") {
		t.Fatalf("after launchd let go %+v", st)
	}
	// A new run starts clean.
	if st := l.Apply(ctx, spec); st.Status != "up" {
		t.Fatalf("a new run %+v", st)
	}
}

// A part sent to a worker carries the server's folder. When that folder is not on this
// machine, the plist leaves WorkingDirectory out, or launchd fails with exit 78.
func TestLaunchdSkipsAFolderThatIsNotOnThisMachine(t *testing.T) {
	home := t.TempDir()
	fake := &fakeLaunchctl{loaded: map[string]bool{}, print: "gui/501/bench.u.ping = {\n\tstate = not running\n\tlast exit code = 0\n}\n"}
	l := &Launchd{Home: home, UID: 501, Ctl: fake, Path: "/usr/bin:/bin"}
	s := &Spec{Slug: "u", Name: "ping", Kind: "schedule", Run: "true", Every: "5m", Root: "/home/dev/not-here"}
	l.Apply(context.Background(), s)
	body, err := os.ReadFile(l.PlistPath(s))
	if err != nil || strings.Contains(string(body), "WorkingDirectory") {
		t.Fatalf("plist should have no WorkingDirectory: %v\n%s", err, body)
	}
	fake.print = "gui/501/bench.u.ping = {\n\tstate = not running\n\tlast exit code = 78\n}\n"
	if got := l.Status(context.Background(), s); got.Status != "failed" {
		t.Fatalf("a schedule that last exited 78 is %+v", got)
	}
}
