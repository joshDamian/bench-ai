package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bench/server-go/partrun"
	bworker "bench/server-go/worker"
)

// Parts on workers end to end (lab_workers.go, worker/parts.go): a real worker linked over the
// server's websocket is placed a part, runs it as a real process with the native runner,
// reports its state, runs its checks and serves its log; a part that leaves its list stops; a
// worker that goes marks its parts unknown; an older worker is never given a part.

func waitLong(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

const gpuFarm = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N3AA
kind: system
stage: live
name: Gpu farm
parts:
  crunch:
    kind: service
    run: sh -c 'echo crunching; date > beat.txt; exec sleep 300'
    needs: [gpu]
    restart: always
promises:
  crunching:
    says: The crunch part is running
    check: { up: { part: crunch } }
  beating:
    says: The beat file was written in the last 10 minutes
    check: { fresh: { file: beat.txt, within: 10m } }
`

func partStateOf(t *testing.T, svc *Service, part string) *Obj {
	t.Helper()
	u, err := svc.Lab.Unit("gpu-farm", "")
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

func promiseOf(t *testing.T, svc *Service, name string) *Obj {
	t.Helper()
	u, _ := svc.Lab.Unit("gpu-farm", "")
	for _, p := range objs(u.Get("promises")) {
		if p.Str("name") == name {
			return p.ObjAt("state")
		}
	}
	return nil
}

func TestAPartRunsOnAWorkerEndToEnd(t *testing.T) {
	svc := labService(t)
	ts := labServer(t, svc)
	labProject(t, svc, "lab", map[string]string{".bench/units/gpu-farm.yaml": gpuFarm})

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

	// The part needs gpu: it is placed on Rig, and Rig runs it as a real process.
	svc.Lab.Supervise()
	waitLong(t, "the part to run on the worker", func() bool {
		st := partStateOf(t, svc, "crunch")
		return st != nil && st.Str("status") == "up" && st.Str("machine") == "Rig" && st.Num("pid") > 0
	})
	pid := int(partStateOf(t, svc, "crunch").Num("pid"))
	if pid <= 0 || !processAlive(pid) {
		t.Fatalf("the reported pid %d is not a live process", pid)
	}
	if ev := objs(svc.Lab.Events(LabEventQuery{Unit: "gpu-farm", Kind: "part.started", Limit: 5}).Get("events")); len(ev) == 0 {
		t.Fatal("no part.started event for the part on the worker")
	}

	// Both checks run on the worker and come back kept.
	waitLong(t, "the worker's checks to report", func() bool {
		up, fresh := promiseOf(t, svc, "crunching"), promiseOf(t, svc, "beating")
		return up != nil && fresh != nil && up.ObjAt("result").Str("status") == "ok" && fresh.ObjAt("result").Str("status") == "ok"
	})

	// The log comes from the worker.
	logs, err := svc.Lab.PartLogs("gpu-farm", "", "crunch", 20, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.Str("logs"), "crunching") || logs.Str("machine") != "Rig" {
		t.Fatalf("logs %s", ToJSON(logs))
	}

	// The worker goes: its part is unknown, not up, and not started on the server.
	cancel()
	<-served
	waitLong(t, "the part to be marked unknown", func() bool {
		st := partStateOf(t, svc, "crunch")
		return st != nil && st.Str("status") == "unknown"
	})
	native.Stop(context.Background(), &partrun.Spec{Slug: "gpu-farm", Name: "crunch"})
}

func TestAPartLeavesTheWorkerWhenItIsRemoved(t *testing.T) {
	svc := labService(t)
	ts := labServer(t, svc)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/gpu-farm.yaml": gpuFarm})
	_, token := enrolWorker(t, ts.URL, O("name", "Rig", "platform", "linux", "labels", []any{"gpu"}, "slots", 1))
	native := partrun.NewNative(t.TempDir())
	t.Cleanup(native.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, err := bworker.DialWith(ctx, bworker.Config{Server: ts.URL, Token: token, Name: "Rig", Platform: "linux",
		Labels: []string{"gpu"}, Kinds: []string{"exec"}, Slots: 1}, bworker.NewPartsWith(native))
	if err != nil {
		t.Fatal(err)
	}
	go conn.Serve(ctx)
	spec := &partrun.Spec{Slug: "gpu-farm", Name: "crunch"}
	waitLong(t, "the worker to run the part", func() bool {
		svc.Lab.Supervise()
		return native.Status(context.Background(), spec).Status == "up"
	})
	pid := native.Status(context.Background(), spec).Pid

	// The person archives the unit: the worker is sent an empty list and stops the process.
	if err := os.WriteFile(filepath.Join(dir, ".bench/units/gpu-farm.yaml"),
		[]byte(strings.Replace(gpuFarm, "stage: live", "stage: archived", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, dir, "archive")
	svc.Lab.IndexAll()
	waitLong(t, "the worker to stop the part", func() bool {
		svc.Lab.Supervise()
		return native.Status(context.Background(), spec).Status != "up" && !processAlive(pid)
	})
}

func TestAnOlderWorkerIsNeverGivenAPart(t *testing.T) {
	svc := labService(t)
	ts := labServer(t, svc)
	labProject(t, svc, "lab", map[string]string{".bench/units/gpu-farm.yaml": gpuFarm})
	_, fw := workerPair(t, ts, svc, "Old", []any{"gpu"}, 1) // a hello with no supervisor field
	// The hello starts a round in the background; a Supervise call during it is skipped, so wait
	// for a round to have written the part's state.
	var st *Obj
	waitLong(t, "a round to place the part", func() bool {
		svc.Lab.Supervise()
		st = partStateOf(t, svc, "crunch")
		return st != nil && st.Str("detail") != "Not checked yet."
	})
	if st == nil || st.Str("machine") == "Old" || st.Str("status") == "up" {
		t.Fatalf("an old worker was given the part: %s", ToJSON(st))
	}
	if !strings.Contains(st.Str("detail"), "gpu") {
		t.Fatalf("the part does not say why it waits: %s", ToJSON(st))
	}
	// Nothing was sent to the old worker: a short read finds no message.
	rctx, rcancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer rcancel()
	if _, raw, err := fw.conn.Read(rctx); err == nil {
		t.Fatalf("the old worker was sent %s", raw)
	}
}

// processAlive says whether a process with this pid exists (signal 0 checks without sending).
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscallZero) == nil
}
