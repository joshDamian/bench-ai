package bench

// Dependencies (lab_deps.go, docs/SYSTEMS.md 14b): degraded with one event each way, the
// supervisor's apply order with cycles, and the archive refusal.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freshPromise is a promise kept while file is newer than ten minutes. It breaks and recovers
// after one result, so one check round moves it.
func freshPromise(file string) string {
	return `promises:
  beat:
    says: The beat file was written in the last 10 minutes.
    fail_after: 1
    recover_after: 1
    check: { fresh: { file: ` + file + `, within: 10m } }
`
}

// expireAllChecks makes every promise of every unit due again, keeping what each knows.
func expireAllChecks(t *testing.T, svc *Service) {
	t.Helper()
	for _, row := range svc.Store.all("SELECT key,promises FROM unit_state") {
		pr, _ := jsonCol(row.Get("promises")).(*Obj)
		if pr == nil {
			continue
		}
		for _, k := range pr.Keys() {
			if o := pr.ObjAt(k); o != nil {
				o.Set("checked_at", "")
			}
		}
		svc.Store.exec("UPDATE unit_state SET promises=? WHERE key=?", string(ToJSON(pr)), row.Str("key"))
	}
}

func setAge(t *testing.T, path string, age time.Duration) {
	t.Helper()
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func checkRound(t *testing.T, svc *Service) {
	t.Helper()
	expireAllChecks(t, svc)
	svc.Lab.CheckDue()
}

func TestDegradedAppearsAndClearsWithOneEventEachWay(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "lab", map[string]string{
		".bench/units/vault.yaml":  liveUnit(idVault, "vault", "Vault", freshPromise("vault/beat.txt")),
		".bench/units/trader.yaml": liveUnit(idTrader, "trader", "Trader", "uses: [vault]\n"+freshPromise("trader/beat.txt")),
		"vault/beat.txt":           "beat",
		"trader/beat.txt":          "beat",
	})
	vaultBeat, traderBeat := filepath.Join(dir, "vault/beat.txt"), filepath.Join(dir, "trader/beat.txt")
	count := func(kind string) int { return len(unitEvents(t, svc, idTrader, kind)) }

	svc.Lab.CheckDue()
	if s := unitBySlug(t, svc, "trader").Str("state"); s != "kept" {
		t.Fatalf("trader starts %q, want kept", s)
	}
	if count("unit.degraded") != 0 {
		t.Fatal("a degraded event before anything broke")
	}

	// The Vault breaks: the Trader shows degraded, names the Vault, and gets one event.
	setAge(t, vaultBeat, time.Hour)
	checkRound(t, svc)
	if s := unitBySlug(t, svc, "vault").Str("state"); s != "broken" {
		t.Fatalf("vault %q, want broken", s)
	}
	tr := unitBySlug(t, svc, "trader")
	if tr.Str("state") != "degraded" {
		t.Fatalf("trader %q, want degraded: %s", tr.Str("state"), ToJSON(tr))
	}
	w := objs(tr.Get("waiting_on"))
	if len(w) != 1 || w[0].Str("slug") != "vault" || w[0].Str("name") != "Vault" || w[0].Str("id") != idVault {
		t.Fatalf("waiting_on %s", ToJSON(tr.Get("waiting_on")))
	}
	if p := tr.ObjAt("pulse"); p == nil || p.Str("state") != "failing" || p.Str("text") != "Waiting on Vault" {
		t.Fatalf("pulse %s", ToJSON(tr.Get("pulse")))
	}
	if tr.Num("attention") != 2 {
		t.Fatalf("attention %v, want 2 (after broken, before at risk)", tr.Num("attention"))
	}
	page := svc.Lab.Units(UnitQuery{}, false)
	if n := page.ObjAt("counts").ObjAt("health").Num("degraded"); n != 1 {
		t.Fatalf("counts %s", ToJSON(page.Get("counts")))
	}
	if list := objs(page.Get("units")); list[0].Str("slug") != "vault" || list[1].Str("slug") != "trader" {
		t.Fatalf("order: broken, then degraded; got %s, %s", list[0].Str("slug"), list[1].Str("slug"))
	}
	if got := unitList(t, svc, UnitQuery{Health: "degraded"}); len(got) != 1 || got[0].Str("slug") != "trader" {
		t.Fatalf("health=degraded filter gave %d units", len(got))
	}
	degraded := unitEvents(t, svc, idTrader, "unit.degraded")
	if len(degraded) != 1 {
		t.Fatalf("degraded events %d, want 1", len(degraded))
	}
	if s := degraded[0].Str("summary"); !strings.Contains(s, "Trader is degraded") || !strings.Contains(s, "Vault") {
		t.Fatalf("summary %q", s)
	}
	broke := unitEvents(t, svc, idVault, "promise.broken")
	if len(broke) != 1 || degraded[0].Num("caused_by") != broke[0].Num("id") {
		t.Fatalf("the degraded event must point at the promise that broke: %s", ToJSON(degraded[0]))
	}
	if len(unitEvents(t, svc, idVault, "unit.degraded")) != 0 {
		t.Fatal("the broken unit itself is not degraded")
	}

	// More rounds, a reindex and a restart's sync write nothing new.
	checkRound(t, svc)
	svc.Lab.IndexAll()
	svc.Lab.syncDegraded()
	if count("unit.degraded") != 1 || count("unit.recovered") != 0 {
		t.Fatalf("repeat rounds wrote events: degraded %d recovered %d", count("unit.degraded"), count("unit.recovered"))
	}

	// The Trader's own promise breaks too: its own broken promise wins over degraded. The wait
	// is outranked, not over, so no event either way.
	setAge(t, traderBeat, time.Hour)
	checkRound(t, svc)
	tr = unitBySlug(t, svc, "trader")
	if tr.Str("state") != "broken" {
		t.Fatalf("trader %q, want broken: its own broken promise wins", tr.Str("state"))
	}
	if p := tr.ObjAt("pulse"); p == nil || p.Str("text") == "Waiting on Vault" {
		t.Fatalf("a broken unit's pulse speaks of its own promise: %s", ToJSON(tr.Get("pulse")))
	}
	if count("unit.degraded") != 1 || count("unit.recovered") != 0 {
		t.Fatalf("own break wrote events: degraded %d recovered %d", count("unit.degraded"), count("unit.recovered"))
	}
	setAge(t, traderBeat, 0)
	checkRound(t, svc)
	if s := unitBySlug(t, svc, "trader").Str("state"); s != "degraded" {
		t.Fatalf("trader %q, want degraded again", s)
	}

	// The Vault recovers: the Trader clears with exactly one event.
	setAge(t, vaultBeat, 0)
	checkRound(t, svc)
	tr = unitBySlug(t, svc, "trader")
	if tr.Str("state") != "kept" || len(objs(tr.Get("waiting_on"))) != 0 {
		t.Fatalf("trader %q waiting %s, want kept and waiting on nothing", tr.Str("state"), ToJSON(tr.Get("waiting_on")))
	}
	checkRound(t, svc)
	if count("unit.degraded") != 1 || count("unit.recovered") != 1 {
		t.Fatalf("after recovery: degraded %d recovered %d, want 1 and 1", count("unit.degraded"), count("unit.recovered"))
	}
	rec := unitEvents(t, svc, idTrader, "unit.recovered")[0]
	if rec.Num("caused_by") != degraded[0].Num("id") {
		t.Fatalf("the recovered event must point at the degraded one: %s", ToJSON(rec))
	}
}

// A paused or draft Unit is not degraded: it is not running for the Unit it uses to fail.
func TestDegradedIsOnlyForLiveUnpausedUnits(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "lab", map[string]string{
		".bench/units/vault.yaml": liveUnit(idVault, "vault", "Vault", freshPromise("vault/beat.txt")),
		".bench/units/desk.yaml":  manifest(idDesk, "desk", "system", "draft", "Desk") + "uses: [vault]\n",
		"vault/beat.txt":          "beat",
	})
	setAge(t, filepath.Join(dir, "vault/beat.txt"), time.Hour)
	svc.Lab.CheckDue()
	if s := unitBySlug(t, svc, "desk").Str("state"); s == "degraded" {
		t.Fatal("a draft unit shows degraded")
	}
	if n := len(unitEvents(t, svc, idDesk, "unit.degraded")); n != 0 {
		t.Fatalf("a draft unit got %d degraded events", n)
	}
}

// --- order --------------------------------------------------------------------------------------

func servicePart(name string) string {
	return "parts:\n  " + name + ":\n    kind: service\n    says: A service.\n    run: sleep 1000\n"
}

func TestSupervisorAppliesWhatAUnitUsesFirst(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	// By name, alpha comes before zulu; alpha uses zulu, so zulu's part must be applied first.
	labProject(t, svc, "lab", map[string]string{
		".bench/units/alpha.yaml": liveUnit(idTrader, "alpha", "Alpha", "uses: [zulu]\n"+servicePart("web")),
		".bench/units/zulu.yaml":  liveUnit(idVault, "zulu", "Zulu", servicePart("db")),
		".bench/units/mike.yaml":  liveUnit(idDesk, "mike", "Mike", servicePart("api")),
	})
	svc.Lab.Supervise()
	got := strings.Join(fr.order, " ")
	want := "bench-zulu-db bench-alpha-web bench-mike-api"
	if got != want {
		t.Fatalf("apply order %q, want %q", got, want)
	}
}

func TestACycleIsAProblemNotAHang(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/dog.yaml": liveUnit(idVault, "dog", "Dog", "uses: [cat]\n"+servicePart("bark")),
		".bench/units/cat.yaml": liveUnit(idTrader, "cat", "Cat", "uses: [dog]\n"+servicePart("purr")),
		".bench/units/ant.yaml": liveUnit(idDesk, "ant", "Ant", "uses: [dog]\n"+servicePart("dig")),
	})
	done := make(chan struct{})
	go func() { svc.Lab.Supervise(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the supervisor hung on a cycle in uses")
	}
	// The cycle's Units go in name order, and the Unit that uses the cycle comes after it.
	if got, want := strings.Join(fr.order, " "), "bench-cat-purr bench-dog-bark bench-ant-dig"; got != want {
		t.Fatalf("apply order %q, want %q", got, want)
	}
	for _, slug := range []string{"cat", "dog"} {
		found := false
		for _, p := range unitProblems(t, svc, slug) {
			found = found || strings.Contains(p, "dependency cycle")
		}
		if !found {
			t.Fatalf("%s has no cycle problem: %v", slug, unitProblems(t, svc, slug))
		}
	}
	for _, p := range unitProblems(t, svc, "ant") {
		if strings.Contains(p, "dependency cycle") {
			t.Fatalf("ant is not in the cycle but has its problem: %s", p)
		}
	}
}

func TestApplyOrderRanks(t *testing.T) {
	rank := applyOrder([]depNode{
		{key: "c", slug: "c", name: "C", uses: []string{"b"}},
		{key: "b", slug: "b", name: "B", uses: []string{"a"}},
		{key: "a", slug: "a", name: "A"},
		{key: "x", slug: "x", name: "X", uses: []string{"y"}},
		{key: "y", slug: "y", name: "Y", uses: []string{"x", "a"}},
		{key: "self", slug: "self", name: "Self", uses: []string{"self", "missing"}},
	})
	if !(rank["a"] < rank["b"] && rank["b"] < rank["c"]) {
		t.Fatalf("chain order wrong: %v", rank)
	}
	if !(rank["a"] < rank["x"] && rank["x"] < rank["y"]) {
		t.Fatalf("a cycle goes after what it uses, in name order: %v", rank)
	}
	if len(rank) != 6 {
		t.Fatalf("every unit gets a place: %v", rank)
	}
}

// --- safety ---------------------------------------------------------------------------------------

func TestArchiveIsRefusedWhileALiveUnitUsesIt(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/vault.yaml":  liveUnit(idVault, "vault", "Vault", ""),
		".bench/units/trader.yaml": liveUnit(idTrader, "trader", "Trader", "uses: [vault]\n"),
		".bench/units/desk.yaml":   liveUnit(idDesk, "desk", "Desk", "uses: [vault]\n"),
	})
	_, err := svc.Lab.Archive("vault", personActor())
	if err == nil {
		t.Fatal("archiving a unit that live units use must be refused")
	}
	if he, ok := err.(*HTTPError); !ok || he.Status != 409 {
		t.Fatalf("refusal %v, want a 409", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "Desk and Trader") || !strings.Contains(msg, "Vault cannot be archived") {
		t.Fatalf("the refusal must name the users: %q", msg)
	}
	if s := unitBySlug(t, svc, "vault").Str("stage"); s != "live" {
		t.Fatalf("vault stage %q after a refusal", s)
	}
	// An agent's manifest change to archive it is refused the same way, and asks nobody.
	agent := gateActor{Kind: "agent", ID: "s1"}
	if _, err := svc.Lab.applyPatch("vault", "stage: archived\n", agent); err == nil || !strings.Contains(err.Error(), "Trader") {
		t.Fatalf("agent archive: %v", err)
	}
	if n := svc.Lab.Approvals("pending").Num("pending"); n != 0 {
		t.Fatalf("a refused archive left %v approvals waiting", n)
	}

	// Archiving one dependent is not enough; archiving both, or dropping the uses, is.
	if _, err := svc.Lab.Archive("trader", personActor()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lab.Archive("vault", personActor()); err == nil || strings.Contains(err.Error(), "Trader") || !strings.Contains(err.Error(), "Desk") {
		t.Fatalf("with only Desk left the refusal must name Desk alone: %v", err)
	}
	if _, err := svc.Lab.applyPatch("desk", "uses: []\n", personActor()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lab.Archive("vault", personActor()); err != nil {
		t.Fatalf("archive after the users went: %v", err)
	}
	if s := unitBySlug(t, svc, "vault").Str("stage"); s != "archived" {
		t.Fatalf("vault stage %q, want archived", s)
	}
}
