package bench

// The runners: how a part is started on a machine (docs/SYSTEMS.md section 5). A runner is a
// small plugin with one contract: Apply, Stop, Status, Logs. The runners themselves (systemd,
// launchd and native) are in the partrun package, which the worker shares.
//
// A part is never a child of Bench. It is handed to the machine's init system, so a Bench
// restart or upgrade does not stop a trading service, and the OS gives it a cgroup, a restart
// policy and a log.

import (
	"context"
	"path/filepath"

	"bench/server-go/partrun"
)

// PartSpec is everything a runner needs for one part. It is built from the manifest and the
// project's folder, and its fingerprint says whether the manifest changed.
type PartSpec struct {
	UnitKey, UnitID, Slug, Name, Kind string
	Run, Root, Restart, Every, Cron   string
	Timeout                           string
	Fingerprint                       string
}

// unitName is the systemd unit name for the part: stable, and derived from names a person can
// read. It is also how a part is found again after Bench restarts.
func (s *PartSpec) unitName() string { return s.run().UnitName() }

// PartRunner runs parts of one kind on one machine.
type PartRunner interface {
	Name() string
	Apply(ctx context.Context, s *PartSpec) *Obj
	Stop(ctx context.Context, s *PartSpec) *Obj
	Status(ctx context.Context, s *PartSpec) *Obj
	Logs(ctx context.Context, s *PartSpec, lines int, since string) (string, error)
}

// --- runners from partrun ------------------------------------------------------------------

// partRunner gives a partrun runner (systemd, launchd or native) the server's PartRunner
// contract. The runners themselves live in partrun so a worker runs parts the same way.
type partRunner struct{ r partrun.Runner }

func (p partRunner) Name() string { return p.r.Name() }

func (p partRunner) Apply(ctx context.Context, s *PartSpec) *Obj { return stateObj(p.r.Apply(ctx, s.run())) }

func (p partRunner) Stop(ctx context.Context, s *PartSpec) *Obj { return stateObj(p.r.Stop(ctx, s.run())) }

func (p partRunner) Status(ctx context.Context, s *PartSpec) *Obj {
	return stateObj(p.r.Status(ctx, s.run()))
}

func (p partRunner) Logs(ctx context.Context, s *PartSpec, lines int, since string) (string, error) {
	return p.r.Logs(ctx, s.run(), lines, since)
}

func (s *PartSpec) run() *partrun.Spec {
	return &partrun.Spec{UnitKey: s.UnitKey, UnitID: s.UnitID, Slug: s.Slug, Name: s.Name, Kind: s.Kind,
		Run: s.Run, Root: s.Root, Restart: s.Restart, Every: s.Every, Cron: s.Cron, Timeout: s.Timeout,
		Fingerprint: s.Fingerprint}
}

// stateObj is a runner's state in the one shape every part's observed state has.
func stateObj(st partrun.State) *Obj {
	var pid any
	if st.Pid > 0 {
		pid = float64(st.Pid)
	}
	o := partState(st.Status, st.Detail, pid)
	if st.LastExit != nil {
		o.Set("last_exit", float64(*st.LastExit))
	}
	return o
}

func newSystemdRunner() PartRunner { return partRunner{partrun.Systemd{}} }

// newMachineRunner is the runner for this server: systemd where the user has one, launchd on a
// Mac, and the native runner everywhere else (docs/SYSTEMS.md section 5). BENCH_RUNNER names
// one outright. The native runner keeps its pid files and logs below dataDir.
func newMachineRunner(goos, want, dataDir string, systemdUser func() bool) PartRunner {
	switch partrun.Choose(goos, want, systemdUser) {
	case "launchd":
		return partRunner{partrun.NewLaunchd()}
	case "native":
		return partRunner{partrun.NewNative(filepath.Join(dataDir, "parts"))}
	}
	return newSystemdRunner()
}

// partState is the one shape every part's observed state has.
func partState(status, detail string, pid any) *Obj {
	return O("status", status, "detail", detail, "pid", pid, "since", "", "checked_at", isoNow())
}

// calendarFromCron turns a five-field cron expression into the systemd calendar syntax.
func calendarFromCron(expr string) (string, error) { return partrun.CalendarFromCron(expr) }

// --- a runner for tests -----------------------------------------------------------------------

// fakeRunner records what it was asked to do. It is never used by the server.
type fakeRunner struct {
	applied    map[string]*PartSpec
	count      map[string]int
	stopped    map[string]bool
	status     map[string]string
	logs       string
	applyState string // when set, Apply answers with it instead of up
	applyNote  string
	order      []string // every Apply, in the order it was asked for
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{applied: map[string]*PartSpec{}, count: map[string]int{}, stopped: map[string]bool{}, status: map[string]string{}}
}

func (f *fakeRunner) Name() string { return "fake" }

func (f *fakeRunner) Apply(ctx context.Context, s *PartSpec) *Obj {
	f.applied[s.unitName()] = s
	f.count[s.unitName()]++
	f.order = append(f.order, s.unitName())
	f.stopped[s.unitName()] = false
	if f.applyState != "" && f.applyState != "up" {
		f.status[s.unitName()] = f.applyState
		return partState(f.applyState, f.applyNote, nil)
	}
	f.status[s.unitName()] = "up"
	return partState("up", "Started by the fake runner.", nil)
}

func (f *fakeRunner) Stop(ctx context.Context, s *PartSpec) *Obj {
	f.stopped[s.unitName()] = true
	f.status[s.unitName()] = "down"
	return partState("down", "Stopped by the fake runner.", nil)
}

func (f *fakeRunner) Status(ctx context.Context, s *PartSpec) *Obj {
	status := f.status[s.unitName()]
	if status == "" {
		status = "down"
	}
	return partState(status, "The fake runner says "+status+".", nil)
}

func (f *fakeRunner) Logs(ctx context.Context, s *PartSpec, lines int, since string) (string, error) {
	return f.logs, nil
}
