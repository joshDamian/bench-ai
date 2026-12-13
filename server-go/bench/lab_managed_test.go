package bench

// Units without code (docs/SYSTEMS.md 14b and section 15, decision 3): unit_create with no
// project makes a small git repository for the Unit and adds it as a project.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnitCreateWithoutAProjectMakesARepository(t *testing.T) {
	svc := labService(t)
	projects := t.TempDir()
	svc.Store.SetSetting("projects_dir", projects)

	res, err := svc.Lab.CreateUnit(UnitCreate{Slug: "notes-desk", Name: "Notes desk", Kind: "system",
		Purpose: "Keeps the desk's notes."}, personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("decision") != "allow" || res.ObjAt("project") == nil || !res.ObjAt("project").Bool("managed") {
		t.Fatalf("create %s", ToJSON(res))
	}
	repo := filepath.Join(projects, "notes-desk")
	if res.ObjAt("project").Str("path") != repo {
		t.Fatalf("repo at %q, want %q", res.ObjAt("project").Str("path"), repo)
	}
	// One commit, holding the manifest and the runbook and nothing else.
	if n, err := Git(repo, []string{"rev-list", "--count", "HEAD"}); err != nil || strings.TrimSpace(n) != "1" {
		t.Fatalf("commits %q %v, want 1", n, err)
	}
	files, _ := Git(repo, []string{"ls-tree", "-r", "--name-only", "HEAD"})
	if got := strings.Fields(files); strings.Join(got, " ") != ".bench/runbooks/notes-desk.md .bench/units/notes-desk.yaml" {
		t.Fatalf("first commit holds %v", got)
	}
	if msg, _ := Git(repo, []string{"log", "-1", "--format=%s"}); strings.TrimSpace(msg) != "Create notes-desk" {
		t.Fatalf("commit message %q", msg)
	}
	if st, _ := Git(repo, []string{"status", "--porcelain"}); strings.TrimSpace(st) != "" {
		t.Fatalf("the new repository is not clean: %q", st)
	}

	// It is a project, and the Unit is in the registry, valid, with its runbook.
	p := svc.Store.ProjectByPath(repo)
	if p == nil || p.Str("name") != "notes-desk" {
		t.Fatalf("project %s", ToJSON(p))
	}
	u := unitBySlug(t, svc, "notes-desk")
	if u.Str("id") != res.Str("id") || u.Str("stage") != "draft" || !u.Bool("valid") || u.ObjAt("project").Str("id") != p.Str("id") {
		t.Fatalf("indexed unit %s", ToJSON(u))
	}
	if rb, err := svc.Lab.UnitRunbook("notes-desk", ""); err != nil || !rb.Bool("found") || !strings.Contains(rb.Str("text"), "## Log") {
		t.Fatalf("runbook %v %s", err, ToJSON(rb))
	}
	if ev := unitEvents(t, svc, res.Str("id"), "unit.created"); len(ev) != 1 || !ev[0].ObjAt("data").Bool("managed") {
		t.Fatalf("created events %s", ToJSON(ev))
	}

	// The slug is taken now, and a folder already in the way is refused without touching it.
	if _, err := svc.Lab.CreateUnit(UnitCreate{Slug: "notes-desk", Name: "Again", Kind: "system"}, personActor()); !isStatus(err, 409) {
		t.Fatalf("a second notes-desk: %v", err)
	}
	inWay := filepath.Join(projects, "in-the-way")
	os.MkdirAll(inWay, 0o755)
	os.WriteFile(filepath.Join(inWay, "keep.txt"), []byte("mine"), 0o644)
	if _, err := svc.Lab.CreateUnit(UnitCreate{Slug: "in-the-way", Name: "In the way", Kind: "system"}, personActor()); !isStatus(err, 409) {
		t.Fatalf("a folder in the way: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(inWay, "keep.txt")); string(b) != "mine" || IsRepo(inWay) {
		t.Fatal("a refused create touched the folder in the way")
	}
}

// An agent's create with no project asks first and makes nothing; the person's answer makes it.
func TestAnAgentsUnitWithoutCodeWaitsForThePerson(t *testing.T) {
	svc := labService(t)
	projects := t.TempDir()
	svc.Store.SetSetting("projects_dir", projects)
	res, err := svc.Lab.CreateUnit(UnitCreate{Slug: "inbox", Name: "Inbox", Kind: "resource"}, gateActor{Kind: "agent", ID: "s1"})
	if err != nil || res.Str("decision") != "ask" {
		t.Fatalf("agent create: %v %s", err, ToJSON(res))
	}
	repo := filepath.Join(projects, "inbox")
	if _, err := os.Stat(repo); err == nil {
		t.Fatal("an ask made the repository before the answer")
	}
	ans, err := svc.Lab.AnswerApproval(int64(res.ObjAt("approval").Num("id")), "allow", "person", false)
	if err != nil || !strings.HasPrefix(ans.Str("result"), "created: ") {
		t.Fatalf("answer %v %s", err, ToJSON(ans))
	}
	if n, _ := Git(repo, []string{"rev-list", "--count", "HEAD"}); strings.TrimSpace(n) != "1" {
		t.Fatalf("commits %q, want 1", n)
	}
	if u := unitBySlug(t, svc, "inbox"); u.Str("id") != res.Str("id") {
		t.Fatalf("the unit made on the answer has id %q, the approval named %q", u.Str("id"), res.Str("id"))
	}
}
