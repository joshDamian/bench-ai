package bench

// The check kinds beyond up and http: fresh, silence, metric and script
// (docs/SYSTEMS.md section 6). The kinds themselves live in partrun, so the server and a
// worker judge a promise the same way; these wrappers give them the server's manifest
// objects, and keep a silence promise's cursor in SQLite.

import (
	"context"
	"time"

	"bench/server-go/partrun"
)

// checkBudget bounds one promise check. The check itself enforces the tighter limits it was
// given; this is the outer stop that keeps one bad script from holding a worker slot.
func checkBudget(p *UnitPromise) time.Duration {
	return partrun.Budget(p.Check.Kind, argsOf(p.Check.Arg))
}

// argsOf gives a check's options to partrun, or nil when the check is written as a string.
func argsOf(arg any) partrun.Args {
	if o, ok := arg.(*Obj); ok && o != nil {
		return o
	}
	return nil
}

// resultObj is a check's result in the shape the registry stores.
func resultObj(r partrun.Result) *Obj {
	return O("status", r.Status, "summary", r.Summary, "facts", factsObj(r.Facts), "action", r.Action)
}

func factsObj(f *partrun.Facts) *Obj {
	out := O()
	for _, k := range f.Keys() {
		out.Set(k, plainValue(f.Get(k)))
	}
	return out
}

func plainValue(v any) any {
	switch x := v.(type) {
	case *partrun.Facts:
		return factsObj(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = plainValue(e)
		}
		return out
	}
	return v
}

// --- fresh, metric, script ----------------------------------------------------------------------

func (r *Registry) freshResult(c *checkItem) *Obj {
	return resultObj(partrun.Fresh(c.repo, argsOf(c.promise.Check.Arg)))
}

func (r *Registry) metricResult(ctx context.Context, c *checkItem) *Obj {
	return resultObj(partrun.Metric(ctx, c.repo, argsOf(c.promise.Check.Arg)))
}

func (r *Registry) scriptResult(ctx context.Context, c *checkItem) *Obj {
	return resultObj(partrun.Script(ctx, c.repo, c.promise.Check.Arg))
}

// --- silence ------------------------------------------------------------------------------------

// The silence cursor survives a restart in the check_cursors table, so a match is not lost
// between rounds or missed because the server came back up.
func (r *Registry) loadCursor(key, promise string) partrun.Cursor {
	var cur partrun.Cursor
	var last string
	err := r.svc.Store.DB.QueryRow(`SELECT path,size,last_match_at FROM check_cursors WHERE key=? AND promise=?`,
		key, promise).Scan(&cur.Path, &cur.Size, &last)
	if err != nil {
		return partrun.Cursor{}
	}
	if t, ok := parseISO(last); ok {
		cur.LastMatch = t
	}
	return cur
}

func (r *Registry) saveCursor(key, promise string, cur partrun.Cursor) {
	last := ""
	if !cur.LastMatch.IsZero() {
		last = isoTime(cur.LastMatch)
	}
	r.svc.Store.DB.Exec(`INSERT INTO check_cursors(key,promise,path,size,last_match_at,last_scan_at)
		VALUES(?,?,?,?,?,?)
		ON CONFLICT(key,promise) DO UPDATE SET path=excluded.path,size=excluded.size,
		last_match_at=excluded.last_match_at,last_scan_at=excluded.last_scan_at`,
		key, promise, cur.Path, cur.Size, last, isoNow())
}

func (r *Registry) silenceResult(c *checkItem) *Obj {
	res, next, save := partrun.Silence(c.repo, argsOf(c.promise.Check.Arg), r.loadCursor(c.key, c.promise.Name))
	if save {
		r.saveCursor(c.key, c.promise.Name, next)
	}
	return resultObj(res)
}

// --- small helpers ------------------------------------------------------------------------------

// repoFullPath joins a manifest path to the repository, refusing anything that leaves it or
// a repository that is not known.
func repoFullPath(repo, rel string) (string, bool) { return partrun.RepoFullPath(repo, rel) }
