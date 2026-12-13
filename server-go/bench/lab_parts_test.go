package bench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bench/server-go/partrun"
	bworker "bench/server-go/worker"
)

// Job parts (lab_parts.go; docs/SYSTEMS.md section 14b), run as real short processes by the
// native runner on this server and on a worker linked over the real websocket.

const idJobs = "01JQZ8V0M3X9K7C4T2R6B8N5AA"

const jobsUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N5AA
kind: system
stage: live
name: Recorder
parts:
  seed:
    kind: job
    run: echo ran >> runs.txt; echo seeded
  broken:
    kind: job
    run: echo line one; echo the disk is full; exit 3
  slow:
    kind: job
    run: sleep 30
    timeout: 1s
`

func jobState(t *testing.T, svc *Service, slug, part string) *Obj {
	t.Helper()
	u, err := svc.Lab.Unit(slug, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range objs(u.Get("parts")) {
		if p.Str("name") == part {
			return p.ObjAt("state")
		}
	}
	return nil
}

func lineCount(path string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), "\n")
}

// superviseUntil runs supervisor rounds until ok, as the loop would every 15 seconds.
func superviseUntil(t *testing.T, svc *Service, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		svc.Lab.Supervise()
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestJobRunsOncePerFingerprintAndSaysHowItEnded(t *testing.T) {
	svc := labService(t)
	partsDir := t.TempDir()
	native := partrun.NewNative(partsDir)
	t.Cleanup(native.Close)
	svc.Lab.SetRunner(partRunner{native})
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/recorder.yaml": jobsUnit})
	runs := filepath.Join(dir, "runs.txt")

	superviseUntil(t, svc, "the jobs to end", func() bool {
		return jobState(t, svc, "recorder", "seed").Str("status") == "done" &&
			jobState(t, svc, "recorder", "broken").Str("status") == "failed" &&
			jobState(t, svc, "recorder", "slow").Str("status") == "failed"
	})
	seed := jobState(t, svc, "recorder", "seed")
	if seed.Num("last_exit") != 0 || seed.Get("last_exit") == nil || seed.Str("ended_at") == "" {
		t.Fatalf("seed state %s", ToJSON(seed))
	}
	broken := jobState(t, svc, "recorder", "broken")
	if broken.Num("last_exit") != 3 || !strings.Contains(broken.Str("tail"), "the disk is full") || !strings.Contains(broken.Str("detail"), "code 3") {
		t.Fatalf("broken state %s", ToJSON(broken))
	}
	if slow := jobState(t, svc, "recorder", "slow"); !strings.Contains(slow.Str("detail"), "longer than its timeout") {
		t.Fatalf("slow state %s", ToJSON(slow))
	}
	done := unitEvents(t, svc, idJobs, "part.done")
	if len(done) != 1 || done[0].Str("part") != "seed" {
		t.Fatalf("part.done %s", ToJSON(done))
	}
	var failedBroken *Obj
	for _, ev := range unitEvents(t, svc, idJobs, "part.failed") {
		if ev.Str("part") == "broken" {
			failedBroken = ev
		}
	}
	if failedBroken == nil || failedBroken.ObjAt("data").Num("exit_code") != 3 ||
		!strings.Contains(failedBroken.ObjAt("data").Str("log"), "line one\nthe disk is full") ||
		!strings.Contains(failedBroken.Str("summary"), "broken failed with code 3") {
		t.Fatalf("part.failed for broken %s", ToJSON(failedBroken))
	}
	if n := lineCount(runs); n != 1 {
		t.Fatalf("seed ran %d times, want 1", n)
	}

	// More rounds run nothing again and record nothing new.
	for i := 0; i < 3; i++ {
		svc.Lab.Supervise()
	}
	time.Sleep(200 * time.Millisecond)
	if n := lineCount(runs); n != 1 {
		t.Fatalf("seed ran %d times after more rounds, want 1", n)
	}
	if n := len(unitEvents(t, svc, idJobs, "part.done")) + len(unitEvents(t, svc, idJobs, "part.failed")); n != 3 {
		t.Fatalf("%d end events after more rounds, want 3", n)
	}

	// A restart of Bench, with a runner that remembers nothing, runs nothing again.
	native.Close()
	fresh := NewRegistry(svc)
	fresh.SetRunner(partRunner{partrun.NewNative(partsDir)})
	fresh.Supervise()
	fresh.Supervise()
	time.Sleep(200 * time.Millisecond)
	if n := lineCount(runs); n != 1 {
		t.Fatalf("seed ran %d times after a restart, want 1", n)
	}
	if st := jobState(t, svc, "recorder", "seed"); st.Str("status") != "done" {
		t.Fatalf("seed after a restart: %s", ToJSON(st))
	}

	// The person asks: it runs again.
	res, err := svc.Lab.Control("recorder", "", "seed", "start", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("decision") != "allow" {
		t.Fatalf("start %s", ToJSON(res))
	}
	superviseUntil(t, svc, "the second run to end", func() bool {
		return lineCount(runs) == 2 && len(unitEvents(t, svc, idJobs, "part.done")) == 2
	})

	// A changed fingerprint runs it again, once.
	if _, err := svc.Lab.applyPatch("recorder", "parts:\n  seed:\n    run: echo again >> runs.txt\n", personActor()); err != nil {
		t.Fatal(err)
	}
	superviseUntil(t, svc, "the changed job to run", func() bool {
		return lineCount(runs) == 3 && len(unitEvents(t, svc, idJobs, "part.done")) == 3
	})
	for i := 0; i < 3; i++ {
		svc.Lab.Supervise()
	}
	time.Sleep(200 * time.Millisecond)
	if n := lineCount(runs); n != 3 {
		t.Fatalf("the changed job ran %d times in all, want 3", n)
	}
	if b, _ := os.ReadFile(runs); !strings.HasSuffix(string(b), "again\n") {
		t.Fatalf("runs.txt:\n%s", b)
	}
}

const workerJobUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N5AA
kind: system
stage: live
name: Recorder
parts:
  record:
    kind: job
    run: echo ran >> runs.txt; echo the feed closed; exit 4
    needs: [gpu]
`

func TestJobRunsOnAWorkerOnceAndReportsHowItEnded(t *testing.T) {
	svc := labService(t)
	ts := labServer(t, svc)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/recorder.yaml": workerJobUnit})
	runs := filepath.Join(dir, "runs.txt")

	enroled, token := enrolWorker(t, ts.URL, O("name", "Rig", "platform", "linux", "labels", []any{"gpu"}, "slots", 1))
	native := partrun.NewNative(t.TempDir())
	t.Cleanup(native.Close)
	parts := bworker.NewPartsWith(native)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, err := bworker.DialWith(ctx, bworker.Config{Server: ts.URL, Token: token, Name: "Rig", Platform: "linux",
		Labels: []string{"gpu"}, Kinds: []string{"exec"}, Slots: 1}, parts)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { conn.Serve(ctx); close(served) }()
	waitLong(t, "the worker to say hello", func() bool {
		w := svc.Workers().Worker(enroled.Str("id"))
		return w != nil && truthy(w.Get("online")) && w.Str("supervisor") == "native"
	})

	svc.Lab.Supervise()
	waitLong(t, "the job to fail on the worker", func() bool {
		st := jobState(t, svc, "recorder", "record")
		return st != nil && st.Str("status") == "failed" && st.Str("machine") == "Rig"
	})
	st := jobState(t, svc, "recorder", "record")
	if st.Num("last_exit") != 4 || !strings.Contains(st.Str("tail"), "the feed closed") {
		t.Fatalf("state %s", ToJSON(st))
	}
	failed := unitEvents(t, svc, idJobs, "part.failed")
	if len(failed) != 1 || failed[0].ObjAt("data").Num("exit_code") != 4 || failed[0].ObjAt("data").Str("worker") != "Rig" ||
		!strings.Contains(failed[0].ObjAt("data").Str("log"), "the feed closed") {
		t.Fatalf("part.failed %s", ToJSON(failed))
	}

	// More rounds and more reports run nothing again and record nothing new.
	for i := 0; i < 3; i++ {
		svc.Lab.Supervise()
		parts.Report(context.Background())
	}
	time.Sleep(300 * time.Millisecond)
	if n := lineCount(runs); n != 1 {
		t.Fatalf("the job ran %d times on the worker, want 1", n)
	}
	if n := len(unitEvents(t, svc, idJobs, "part.failed")); n != 1 {
		t.Fatalf("%d part.failed events, want 1", n)
	}

	// The person asks: the worker runs it again.
	if _, err := svc.Lab.Control("recorder", "", "record", "start", personActor()); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "the second run on the worker", func() bool {
		return lineCount(runs) == 2 && len(unitEvents(t, svc, idJobs, "part.failed")) == 2
	})
	cancel()
	<-served
}

func TestSystemdRunsAJobOnceAndReadsHowItEnded(t *testing.T) {
	if !partrun.SystemdUserWorks() {
		t.Skip("no user systemd here")
	}
	dir := t.TempDir()
	stamp := filepath.Join(dir, "runs.txt")
	sd := partrun.Systemd{}
	spec := &partrun.Spec{Slug: "bench-test-" + strings.ReplaceAll(filepath.Base(dir), "_", "-"), Name: "job", Kind: "job",
		Root: dir, Run: "echo ran >> runs.txt; echo failing now; exit 5", Fingerprint: "f1"}
	t.Cleanup(func() { sd.Stop(context.Background(), spec) })
	ctx := context.Background()
	sd.Apply(ctx, spec)
	var got partrun.State
	for i := 0; i < 100; i++ {
		got = sd.Status(ctx, spec)
		if got.Status == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got.Status != "failed" || got.LastExit == nil || *got.LastExit != 5 {
		t.Fatalf("systemd job state %+v", got)
	}
	// It is never started again by systemd.
	time.Sleep(time.Second)
	if n := lineCount(stamp); n != 1 {
		t.Fatalf("the job ran %d times, want 1", n)
	}
	ok := &partrun.Spec{Slug: spec.Slug, Name: "ok", Kind: "job", Root: dir, Run: "true", Fingerprint: "f1"}
	t.Cleanup(func() { sd.Stop(context.Background(), ok) })
	sd.Apply(ctx, ok)
	for i := 0; i < 100; i++ {
		got = sd.Status(ctx, ok)
		if got.Status == "done" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got.Status != "done" || got.LastExit == nil || *got.LastExit != 0 {
		t.Fatalf("systemd job that ends well: %+v", got)
	}
	if out, _ := exec.Command("systemctl", "--user", "show", "-p", "Restart", "--value", ok.UnitName()).Output(); strings.TrimSpace(string(out)) != "no" {
		t.Fatalf("the job's unit restarts: %q", out)
	}
}
