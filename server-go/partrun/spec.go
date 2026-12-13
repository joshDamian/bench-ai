// Package partrun runs the parts of a Unit on one machine, and checks their promises there
// (docs/SYSTEMS.md sections 5, 6 and 14a). The server and the worker both import it, so a
// part runs the same way and a promise is judged the same way wherever it is placed.
//
// It depends only on the standard library: the worker is a small program, and it must not
// pull in the server.
package partrun

import (
	"context"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// Spec is everything a runner needs for one part. The server builds it from the manifest and
// sends it to the machine the part is placed on.
type Spec struct {
	UnitKey     string            `json:"unit_key"`
	UnitID      string            `json:"unit_id"`
	Slug        string            `json:"slug"`
	Name        string            `json:"name"`
	Kind        string            `json:"kind"` // service, schedule or job
	Run         string            `json:"run"`
	Root        string            `json:"root"`
	Restart     string            `json:"restart,omitempty"` // always, on-failure (default) or never
	Every       string            `json:"every,omitempty"`
	Cron        string            `json:"cron,omitempty"`
	Timeout     string            `json:"timeout,omitempty"` // how long one run of a schedule or a job may take
	Listen      string            `json:"listen,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Fingerprint string            `json:"fingerprint"`
	// Applied changes when the server decides the part must be applied again with the same
	// manifest (a start the gate allowed after the part went down). A worker applies a part
	// again when the fingerprint or this changes.
	Applied string `json:"applied,omitempty"`
}

// UnitName is the part's name for the init system: stable, derived from names a person can
// read, and how a part is found again after Bench or the worker restarts.
func (s *Spec) UnitName() string {
	return safeName("bench-" + s.Slug + "-" + s.Name)
}

// Label is the launchd label: bench.<unit>.<part>.
func (s *Spec) Label() string {
	return safeName("bench." + s.Slug + "." + s.Name)
}

func safeName(name string) string {
	out := make([]rune, 0, len(name))
	for _, c := range name {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == ':' {
			out = append(out, c)
		} else {
			out = append(out, '-')
		}
	}
	return string(out)
}

// State is what a runner says about one part. Status is up, down or unknown; a job that has
// ended is done (it exited 0) or failed (with its exit code in LastExit).
type State struct {
	Status   string `json:"status"`
	Detail   string `json:"detail"`
	Pid      int    `json:"pid,omitempty"`
	Since    string `json:"since,omitempty"`
	LastExit *int   `json:"last_exit,omitempty"`
}

// Runner runs parts on one machine. Apply makes the part run as declared; Stop ends it;
// Status says whether it runs; Logs reads the tail of its output.
type Runner interface {
	Name() string
	Apply(ctx context.Context, s *Spec) State
	Stop(ctx context.Context, s *Spec) State
	Status(ctx context.Context, s *Spec) State
	Logs(ctx context.Context, s *Spec, lines int, since string) (string, error)
}

func st(status, detail string, pid int) State {
	return State{Status: status, Detail: detail, Pid: pid}
}

// --- choosing a runner -------------------------------------------------------------------------

// Choose picks the runner for a machine: launchd on a Mac, systemd where the user has a
// systemd, and the native runner everywhere else. want, when set, overrides the choice (the
// BENCH_RUNNER setting, or a worker's config).
func Choose(goos, want string, systemdUser func() bool) string {
	switch want {
	case "systemd", "launchd", "native":
		return want
	}
	if goos == "darwin" {
		return "launchd"
	}
	if goos == "linux" && systemdUser != nil && systemdUser() {
		return "systemd"
	}
	return "native"
}

// SystemdUserWorks says whether this user has a running systemd to hand parts to.
func SystemdUserWorks() bool {
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, errOut, err := runLimited(ctx, "systemctl", "--user", "show-environment")
	return err == nil && !busDown(errOut)
}

// --- small helpers -------------------------------------------------------------------------------

// runLimited runs a command, captures both streams, and never outlives ctx.
func runLimited(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func isoNow() string { return isoTime(time.Now()) }
