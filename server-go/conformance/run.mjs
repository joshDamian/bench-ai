#!/usr/bin/env node
// Conformance: one scenario, step by step, against the Go server on a fresh data folder and
// its own copy of a test repository, driving the fake Claude CLI. Every answer is normalised -
// ids, times, hashes, paths - and compared with expected.json, the answers recorded when the
// Go server matched the Node server it replaced (and kept up since). Exit 1 when any differs.
//
//   node server-go/conformance/run.mjs [--keep] [--only=<step substring>]
//   node server-go/conformance/run.mjs --update     # a change is meant: record Go's answers
import { spawn, execFileSync } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..', '..');
const fake = path.join(here, 'fake-claude.mjs');
const keep = process.argv.includes('--keep');
const only = process.argv.find((a) => a.startsWith('--only='))?.slice(7);
const update = process.argv.includes('--update');
const expectedFile = path.join(here, 'expected.json');
const goBin = process.env.BENCH_GO_BIN || path.join(repoRoot, 'server-go', 'bin', 'bench-go');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function makeRepo(dir) {
  fs.mkdirSync(dir, { recursive: true });
  const g = (...a) => execFileSync('git', a, { cwd: dir, stdio: 'pipe', env: { ...process.env, GIT_AUTHOR_DATE: '2026-01-01T00:00:00Z', GIT_COMMITTER_DATE: '2026-01-01T00:00:00Z' } });
  g('init', '-q', '-b', 'main');
  g('config', 'user.email', 'test@bench');
  g('config', 'user.name', 'Bench Test');
  fs.writeFileSync(path.join(dir, 'README.md'), '# Demo\n\nA project for conformance.\n');
  fs.writeFileSync(path.join(dir, 'package.json'), JSON.stringify({ name: 'demo', scripts: { test: 'node -e "process.exit(0)"', lint: 'true' } }, null, 2));
  fs.mkdirSync(path.join(dir, 'src'));
  fs.writeFileSync(path.join(dir, 'src', 'index.js'), 'console.log("hi");\n');
  g('add', '-A');
  g('commit', '-qm', 'init');
}

async function start(kind, root, port) {
  const env = { ...process.env, BENCH_CHROMIUM: '/nonexistent', BENCH_ROOT: root, PORT: String(port), BENCH_CLAUDE_BIN: fake, BENCH_PROJECTS_DIR: path.join(root, 'projects'), BENCH_TMP_ROOTS: path.join(root, 'tmp') };
  fs.mkdirSync(path.join(root, 'tmp'), { recursive: true });
  // A shell that runs Bench as a service exports this; the scenario starts an unsupervised
  // server, and the restart step checks that it says so.
  delete env.BENCH_SERVICE;
  delete env.AI_CODE_SERVICE;
  // Whose GitHub sign-in the developer has is not the scenario's answer: it sees none.
  delete env.GH_TOKEN;
  delete env.GITHUB_TOKEN;
  env.GH_CONFIG_DIR = path.join(root, 'gh');
  // The developer's own Claude logins are not the scenario's answer either.
  env.HOME = path.join(root, 'home');
  fs.mkdirSync(env.HOME, { recursive: true });
  // A stand-in login, like the stand-in claude above: the scenario is a machine someone has
  // logged in on, and Bench counts the default Claude login as ready only when it has one.
  fs.mkdirSync(path.join(env.HOME, '.claude'), { recursive: true });
  fs.writeFileSync(path.join(env.HOME, '.claude', '.credentials.json'), '{}');
  const child = spawn(goBin, ['serve'], { env, stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  child.stdout.on('data', (d) => (log += d));
  child.stderr.on('data', (d) => (log += d));
  for (let i = 0; i < 100; i++) {
    try {
      const r = await fetch(`http://127.0.0.1:${port}/api/ping`);
      if (r.ok) return { child, log: () => log, base: `http://127.0.0.1:${port}` };
    } catch {}
    await sleep(100);
  }
  throw new Error(`${kind} did not start:\n${log}`);
}

// --- normalising ----------------------------------------------------------------------

function normaliser(root, repo, home) {
  const ids = new Map();
  const shas = new Map();
  const tag = (map, v, prefix) => {
    if (!map.has(v)) map.set(v, `<${prefix}${map.size + 1}>`);
    return map.get(v);
  };
  const VOLATILE = new Set(['push', 'key', 'created_at', 'updated_at', 'archived_at', 'last_seen_at', 'merged_at', 'check_at', 'started_at', 'ended_at', 'mtime', 'at', 'uptimeMs', 'startedAt', 'pid', 'ms', 'duration_ms', 'expiresIn', 'code_hash', 'qr', 'code', 'removed_at', 'size', 'loadavg', 'memFree', 'diskFree', 'until', 'seen_at', 'next_run_at', 'last_run_at', 'modified', 'sent_at', 'machine', 'supervised_at']);
  const str = (s) => {
    // The temp folder the run made is new each time: <tmp>.
    s = s.split(root).join('<root>').split(repo).join('<repo>').split(home).join('<home>').split(path.dirname(home)).join('<tmp>');
    for (const m of s.match(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g) || []) tag(ids, m, 'id');
    // Ids are also shown cut to 8 or 6 characters: in tool text, and in a task's branch.
    for (const [full, t] of ids) s = s.split(full).join(t).split(full.slice(0, 8)).join(`${t}:8`).replace(new RegExp(`-${full.slice(0, 6)}\\b`, 'g'), `-${t}:6`);
    return s
      .replace(/\b[0-9a-f]{40}\b/g, (m) => tag(shas, m, 'sha'))
      .replace(/\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(\.\d+)?Z?( UTC)?/g, '<time>')
      .replace(/msg_[0-9a-f-]{12}/g, '<msg>')
      .replace(/toolu_[0-9a-f-]{10}/g, '<toolu>')
      .replace(/bench-index-\S+/g, '<index>')
      .replace(/\b[a-z0-9]{8}-[a-z0-9]{1,4}-(?=\S+\.\w+)/g, '<upload>-');
  };
  const walk = (v, key) => {
    if (key && VOLATILE.has(key) && v !== null && v !== undefined) return `<${key}>`;
    if (typeof v === 'string') return str(v);
    if (Array.isArray(v)) return v.map((x) => walk(x));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [str(k), walk(x, k)]));
    return v;
  };
  return walk;
}

// --- the scenario -----------------------------------------------------------------------

async function scenario(srv, repo, root) {
  const out = [];
  const api = async (method, url, body, headers = {}) => {
    const r = await fetch(srv.base + url, { method, headers: { ...(body !== undefined ? { 'content-type': 'application/json' } : {}), ...headers }, body: body !== undefined ? JSON.stringify(body) : undefined });
    const text = await r.text();
    let json;
    try { json = JSON.parse(text); } catch { json = text; }
    return { status: r.status, body: json, headers: Object.fromEntries([...r.headers].filter(([k]) => ['content-type', 'cache-control', 'content-encoding', 'vary', 'content-security-policy', 'content-disposition', 'accept-ranges', 'content-range'].includes(k))) };
  };
  const step = async (name, fn) => {
    if (only && !name.includes(only)) return fn().catch(() => undefined);
    try {
      const v = await fn();
      out.push({ name, value: v });
      return v;
    } catch (e) {
      out.push({ name, value: { threw: String(e.message) } });
    }
  };
  const until = async (fn, ms = 8000) => {
    const end = Date.now() + ms;
    while (Date.now() < end) {
      const v = await fn();
      if (v) return v;
      await sleep(50);
    }
    return null;
  };

  // A WebSocket that records every message, to compare the event stream.
  const events = [];
  const ws = new WebSocket(srv.base.replace('http', 'ws') + '/api/ws');
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  ws.onmessage = (m) => events.push(JSON.parse(m.data));
  await until(() => events.find((e) => e.type === 'hello'));

  await step('ping', () => api('GET', '/api/ping'));
  await step('unauthorized from elsewhere', () => api('GET', '/api/state', undefined, { host: 'phone.example.ts.net' }));
  await step('state, empty', () => api('GET', '/api/state'));
  await step('providers', () => api('GET', '/api/providers'));
  await step('defaults', () => api('GET', '/api/defaults'));
  await step('set defaults', () => api('PUT', '/api/defaults', { mode: 'acceptEdits', effort: 'high' }));
  await step('set defaults: bad effort', () => api('PUT', '/api/defaults', { effort: 'huge' }));
  await step('set defaults back', () => api('PUT', '/api/defaults', { mode: 'default', effort: null }));
  await step('routing default patch', () => api('PUT', '/api/defaults', { routing: { explorer: 'sonnet' } }));
  await step('write must be JSON', () => fetch(srv.base + '/api/projects', { method: 'POST', body: 'x' }).then(async (r) => ({ status: r.status, body: await r.json() })));
  await step('not found', () => api('GET', '/api/nope'));
  await step('add project: not a dir', () => api('POST', '/api/projects', { path: path.join(root, 'nope') }));
  const project = (await step('add project', () => api('POST', '/api/projects', { path: repo }))).body;
  await step('add project again', () => api('POST', '/api/projects', { path: repo }));
  await step('projects', () => api('GET', '/api/projects'));
  await step('project git', () => api('GET', `/api/projects/${project.id}/git`));
  await step('project diff', () => api('GET', `/api/projects/${project.id}/diff`));
  await step('project tree', () => api('GET', `/api/projects/${project.id}/tree`));
  await step('project text', () => api('GET', `/api/projects/${project.id}/text?path=README.md`));
  await step('project text: outside', () => api('GET', `/api/projects/${project.id}/text?path=../x`));
  await step('project text: missing', () => api('GET', `/api/projects/${project.id}/text?path=nope.md`));
  await step('project set check', () => api('PATCH', `/api/projects/${project.id}`, { check_command: 'npm test' }));
  await step('project routing', () => api('PATCH', `/api/projects/${project.id}`, { routing: { implementer: 'opus' } }));
  await step('project routing: bad', () => api('PATCH', `/api/projects/${project.id}`, { routing: { implementer: 'two words' } }));
  await step('fs', () => api('GET', `/api/fs?path=${encodeURIComponent(path.dirname(repo))}`));
  await step('fs mkdir', () => api('POST', '/api/fs/mkdir', { parent: root, name: 'made' }));
  await step('fs mkdir: bad', () => api('POST', '/api/fs/mkdir', { parent: root, name: '.hidden' }));
  await step('create project', () => api('POST', '/api/projects/create', { name: 'Fresh One' }));
  await step('create project: exists', () => api('POST', '/api/projects/create', { name: 'Fresh One' }).then(async (r) => (fs.writeFileSync(path.join(root, 'projects', 'Fresh One', 'x'), ''), api('POST', '/api/projects/create', { name: 'Fresh One' }))));

  // Notes
  await step('notes, none', () => api('GET', '/api/notes'));
  const note = (await step('note create', () => api('POST', '/api/notes', { title: 'KYC flow: cutting spend' }))).body;
  await step('note create, project', () => api('POST', '/api/notes', { project: project.id, title: 'Plan', text: '# The plan\n\nShip it.\n' }));
  await step('notes, project', () => api('GET', `/api/notes?project=${project.id}`));
  await step('note read', () => api('GET', `/api/notes/text?name=${note.name}`));
  await step('note write', () => api('PUT', '/api/notes/text', { name: note.name, text: '# KYC\n\nNew text.\n' }));
  await step('note write: conflict', () => api('PUT', '/api/notes/text', { name: note.name, text: 'x', mtime: 1 }));
  await step('note include', () => api('PATCH', '/api/notes', { name: note.name, include: true }));
  await step('note bad name', () => api('GET', '/api/notes/text?name=../x'));
  await step('notes, global', () => api('GET', '/api/notes'));

  // A session in the checkout, on the fake Claude.
  const s1 = (await step('session create', () => api('POST', '/api/sessions', { projectId: project.id, prompt: 'hello there' }))).body;
  await until(async () => (await api('GET', `/api/sessions/${s1.id}`)).body.session.status === 'idle');
  await step('session after a turn', () => api('GET', `/api/sessions/${s1.id}`));
  await step('session events', () => api('GET', `/api/sessions/${s1.id}/events`));
  // Seen and pinned: Home's state, kept without counting as a change to the session.
  await step('session seen', () => api('POST', `/api/sessions/${s1.id}/seen`, {}));
  await step('session pin', () => api('PATCH', `/api/sessions/${s1.id}`, { pinned: true }));
  await step('session unpin', () => api('PATCH', `/api/sessions/${s1.id}`, { pinned: false }));
  await step('session seen: unknown', () => api('POST', '/api/sessions/nope/seen', {}));
  // Reports: what a session made, from its reports folder.
  await step('reports: none', () => api('GET', '/api/reports'));
  {
    const dir = path.join(root, '.bench', 'attachments', s1.id, 'reports');
    fs.mkdirSync(dir, { recursive: true });
    const write = (name, body, t) => (fs.writeFileSync(path.join(dir, name), body), fs.utimesSync(path.join(dir, name), t, t));
    write('hackathons.md', '# 7 hackathons for Nov-Dec\n\nStellar first.\n', new Date('2030-01-01T00:00:01Z'));
    write('board.html', '<html><head><title>Job board</title></head><body></body></html>', new Date('2030-01-01T00:00:02Z'));
    write('jobs.drafts.json', JSON.stringify({ title: 'Cold emails', drafts: [{ to: 'a@b.co', subject: 'Hi', body: 'Hello', why: 'Fit' }, { to: 'c@d.co', subject: 'Hey', body: 'Hi', why: 'Fit' }] }), new Date('2030-01-01T00:00:03Z'));
    write('notes', 'plain', new Date('2030-01-01T00:00:00Z'));
  }
  await step('reports', () => api('GET', '/api/reports'));
  await step('draft sent', () => api('POST', '/api/reports/drafts', { sessionId: s1.id, file: 'jobs.drafts.json', index: 1 }));
  await step('reports after a draft is sent', () => api('GET', '/api/reports'));
  await step('draft unsent', () => api('POST', '/api/reports/drafts', { sessionId: s1.id, file: 'jobs.drafts.json', index: 1, sent: false }));
  await step('draft: no such index', () => api('POST', '/api/reports/drafts', { sessionId: s1.id, file: 'jobs.drafts.json', index: 9 }));
  await step('draft: not a drafts file', () => api('POST', '/api/reports/drafts', { sessionId: s1.id, file: 'board.html', index: 0 }));
  await step('session events after', () => api('GET', `/api/sessions/${s1.id}/events?after=1`));
  await step('session commands', () => api('GET', `/api/sessions/${s1.id}/commands`));
  await step('session paths', () => api('GET', `/api/sessions/${s1.id}/paths?q=read`));
  await step('session routing', () => api('GET', `/api/sessions/${s1.id}/routing`));
  await step('session files stat', () => api('POST', `/api/sessions/${s1.id}/files/stat`, { paths: ['README.md', 'src/index.js', 'nope.txt', '../etc/passwd'] }));
  await step('session file', () => api('GET', `/api/sessions/${s1.id}/files?path=README.md`));
  await step('session file: range', () => fetch(`${srv.base}/api/sessions/${s1.id}/files?path=README.md`, { headers: { range: 'bytes=0-5' } }).then(async (r) => ({ status: r.status, range: r.headers.get('content-range'), body: await r.text() })));
  await step('session file: download', () => api('GET', `/api/sessions/${s1.id}/files?path=README.md&download=1`));
  await step('session file: missing', () => api('GET', `/api/sessions/${s1.id}/files?path=nope`));
  await step('session second message', async () => {
    const r = await api('POST', `/api/sessions/${s1.id}/messages`, { text: 'BIG 3000' });
    await until(async () => (await api('GET', `/api/sessions/${s1.id}`)).body.session.status === 'idle');
    return r;
  });
  await step('session events big (gzip)', () => fetch(`${srv.base}/api/sessions/${s1.id}/events`, { headers: { 'accept-encoding': 'gzip' } }).then((r) => ({ status: r.status, encoding: r.headers.get('content-encoding'), vary: r.headers.get('vary') })));
  await step('session rename', () => api('PATCH', `/api/sessions/${s1.id}`, { title: 'Renamed' }));
  await step('session mode', () => api('PATCH', `/api/sessions/${s1.id}`, { mode: 'plan' }));
  await step('session mode: bad', () => api('PATCH', `/api/sessions/${s1.id}`, { mode: 'wild' }));
  await step('session model', () => api('PATCH', `/api/sessions/${s1.id}`, { modelId: 'anthropic:claude-sonnet-5' }));
  await step('session model: wrong provider', () => api('PATCH', `/api/sessions/${s1.id}`, { modelId: 'deepseek:deepseek-flash' }));
  await step('session limit', () => api('POST', `/api/sessions/${s1.id}/limit`, { autoResume: false }));
  await step('then: a reply offers next steps', async () => {
    const r = await api('POST', `/api/sessions/${s1.id}/messages`, { text: 'done\nThen: Draft cold emails for the top 3' });
    await until(async () => (await api('GET', `/api/sessions/${s1.id}`)).body.session.status === 'idle');
    return r;
  });
  await step('then: the session holds them', async () => (await api('GET', `/api/sessions/${s1.id}`)).body.session.next_steps);
  await step('send nothing', () => api('POST', `/api/sessions/${s1.id}/messages`, { text: '  ' }));
  await step('upload', () => fetch(`${srv.base}/api/sessions/${s1.id}/uploads?name=report.txt&type=text/plain`, { method: 'POST', headers: { 'content-type': 'application/octet-stream' }, body: 'hello file' }).then(async (r) => ({ status: r.status, body: await r.json() })));
  await step('upload: wrong type', () => fetch(`${srv.base}/api/sessions/${s1.id}/uploads?name=x`, { method: 'POST', headers: { 'content-type': 'text/plain' }, body: 'x' }).then(async (r) => ({ status: r.status, body: await r.json() })));

  // An approval, answered.
  const s2 = (await step('session asking', () => api('POST', '/api/sessions', { projectId: project.id, prompt: 'ASK Bash' }))).body;
  const appr = await until(async () => (await api('GET', `/api/sessions/${s2.id}`)).body.approvals[0]);
  await step('approval waiting', () => api('GET', `/api/sessions/${s2.id}`));
  await step('approval answer', () => api('POST', `/api/approvals/${appr?.id}`, { allow: true }));
  await step('approval answer again', () => api('POST', `/api/approvals/${appr?.id}`, { allow: true }));
  await until(async () => (await api('GET', `/api/sessions/${s2.id}`)).body.session.status === 'idle');
  await step('after approval', () => api('GET', `/api/sessions/${s2.id}/events`));

  // A task: worktree, a bench tool, the check, the merge.
  const t = (await step('task create', () => api('POST', '/api/tasks', { projectId: project.id, title: 'Add a feature', done: 'It works', prompt: 'MCP task_status' }))).body;
  const tid = t?.task?.id;
  await until(async () => (await api('GET', `/api/sessions/${t.session.id}`)).body.session.status === 'idle');
  await step('task tool reply', () => api('GET', `/api/sessions/${t.session.id}/events`));
  await step('task', () => api('GET', `/api/tasks/${tid}`));
  await step('tasks', () => api('GET', '/api/tasks'));
  await step('task diff, empty', () => api('GET', `/api/tasks/${tid}/diff`));
  fs.writeFileSync(path.join(t.task.worktree, 'feature.js'), 'export const f = 1;\n');
  await step('task git, dirty', () => api('GET', `/api/tasks/${tid}/git`));
  await step('task diff', () => api('GET', `/api/tasks/${tid}/diff`));
  await step('task check suggestions', () => api('GET', `/api/tasks/${tid}/check-suggestions`));
  await step('task check', () => api('POST', `/api/tasks/${tid}/check`, {}));
  await step('task edit', () => api('PATCH', `/api/tasks/${tid}`, { title: 'Add the feature', check: 'node -e "process.exit(3)"' }));
  await step('task check fails', () => api('POST', `/api/tasks/${tid}/check`, {}));
  await step('task loop', () => api('PATCH', `/api/tasks/${tid}`, { loop: { max_attempts: 2 } }));
  await step('task loop off', () => api('PATCH', `/api/tasks/${tid}`, { loop: null }));
  // The loop may have started a fix turn; let it finish on both.
  await until(async () => (await api('GET', `/api/sessions/${t.session.id}`)).body.session.status === 'idle', 15000);
  await step('task log', () => api('GET', `/api/tasks/${tid}/log`));
  // task_log and activity are views over events (SYSTEMS.md 14b): the same entries as events.
  await step('task log as events', () => api('GET', '/api/v1/events?kind=task.'));
  await step('activity', () => api('GET', '/api/activity'));
  await step('task commit', () => api('POST', `/api/tasks/${tid}/commit`, { message: 'Add feature.js' }));
  await step('task commit: nothing', () => api('POST', `/api/tasks/${tid}/commit`, {}));
  await step('task update from base', () => api('POST', `/api/tasks/${tid}/update`, {}));
  await step('task merge', () => api('POST', `/api/tasks/${tid}/merge`, { cleanup: true }));
  await step('task after merge', () => api('GET', `/api/tasks/${tid}`));
  await step('task diff after merge', () => api('GET', `/api/tasks/${tid}/diff`));
  await step('task merge again', () => api('POST', `/api/tasks/${tid}/merge`, {}));
  const t2 = (await step('task 2', () => api('POST', '/api/tasks', { projectId: project.id, title: 'Throwaway' }))).body;
  await step('task close', () => api('POST', `/api/tasks/${t2.task.id}/close`, { deleteBranch: false }));
  await step('task reopen', () => api('POST', `/api/tasks/${t2.task.id}/reopen`, {}));
  await step('task 404', () => api('GET', '/api/tasks/nope'));

  // Archive, delete.
  await step('archive', () => api('POST', `/api/sessions/${s2.id}/archive`, {}));
  await step('sessions archived', () => api('GET', `/api/sessions?archived=1`));
  await step('unarchive', () => api('POST', `/api/sessions/${s2.id}/archive`, { archived: false }));
  await step('delete', () => api('DELETE', `/api/sessions/${s2.id}`));
  await step('session 404', () => api('GET', `/api/sessions/${s2.id}`));

  // Ask Bench: no project.
  const ask = (await step('ask session', () => api('POST', '/api/sessions', { prompt: 'MCP overview' }))).body;
  await until(async () => (await api('GET', `/api/sessions/${ask.id}`)).body.session.status === 'idle');
  await step('ask reply', () => api('GET', `/api/sessions/${ask.id}/events`));

  // The rest.
  await step('usage', async () => { const r = await api('GET', '/api/usage'); return { status: r.status, rows: r.body.map((x) => JSON.stringify({ ...x, task_id: !!x.task_id, project_id: !!x.project_id })).sort() }; });
  await step('usage by model', () => api('GET', '/api/usage/models'));
  await step('devices', () => api('GET', '/api/devices'));
  await step('push key', async () => ({ status: (await api('GET', '/api/push/key')).status }));
  await step('push subscribe', () => api('POST', '/api/push/subscribe', { endpoint: 'https://push.example/1', keys: { p256dh: 'x', auth: 'y' } }));
  await step('push choices', () => api('POST', '/api/push/choices', { endpoint: 'https://push.example/1', choices: { finished: false } }));
  await step('push unsubscribe', () => api('POST', '/api/push/unsubscribe', { endpoint: 'https://push.example/1' }));
  await step('pairing', async () => { const r = await api('POST', '/api/pairing', {}); return { status: r.status, keys: Object.keys(r.body) }; });
  await step('pair: bad code', () => api('POST', '/api/pair', { code: 'nope' }));
  await step('server status keys', async () => ({ keys: Object.keys((await api('GET', '/api/server/status')).body).filter((k) => k !== 'server') }));
  await step('metrics keys', async () => { const m = (await api('GET', '/api/metrics')).body; return { keys: Object.keys(m), host: Object.keys(m.host), bench: Object.keys(m.bench).sort() }; });
  await step('update status', async () => { const u = (await api('GET', '/api/server/update')).body; return { keys: Object.keys(u), canUpdate: u.canUpdate }; });
  await step('restart: unsupervised', () => api('POST', '/api/server/restart', {}));
  await step('static index', async () => { const r = await fetch(srv.base + '/'); return { status: r.status, type: r.headers.get('content-type') }; });
  await step('static client route', async () => { const r = await fetch(srv.base + '/p/x/s/y'); return { status: r.status, type: r.headers.get('content-type') }; });
  await step('static missing', async () => ({ status: (await fetch(srv.base + '/nope.js')).status }));
  await step('vendor', async () => { const r = await fetch(srv.base + '/vendor/preact/package.json'); return { status: r.status, cache: r.headers.get('cache-control') }; });

  // The event stream, by type and order, deltas merged.
  ws.close();
  const kinds = [];
  for (const e of events) {
    const k = e.type === 'event' ? `event:${e.event.kind}` : e.type;
    if (k === 'delta' && kinds[kinds.length - 1] === 'delta') continue;
    kinds.push(k);
  }
  out.push({ name: 'event stream (types)', value: [...new Set(kinds)].sort() });
  // Schedules: sessions that start on their own.
  await step('schedules: none', () => api('GET', '/api/schedules'));
  await step('schedule: no days', () => api('POST', '/api/schedules', { title: 'Scan', projectId: project.id, prompt: 'look', time: '08:00', tz: 'Africa/Lagos' }));
  await step('schedule: bad time', () => api('POST', '/api/schedules', { title: 'Scan', projectId: project.id, prompt: 'look', days: [1], time: '8am', tz: 'Africa/Lagos' }));
  await step('schedule: bad zone', () => api('POST', '/api/schedules', { title: 'Scan', projectId: project.id, prompt: 'look', days: [1], time: '08:00', tz: 'Mars/Base' }));
  await step('schedule: bad mode', () => api('POST', '/api/schedules', { title: 'Scan', projectId: project.id, prompt: 'look', days: [1], time: '08:00', tz: 'UTC', mode: 'yolo' }));
  const sch = (await step('schedule add', () => api('POST', '/api/schedules', { title: 'Hackathon scan', projectId: project.id, prompt: 'hello from a schedule', days: [3, 1, 1], time: '08:00', tz: 'Africa/Lagos', mode: 'acceptEdits' }))).body;
  await step('schedule edit', () => api('PATCH', `/api/schedules/${sch.id}`, { days: '1,2,3,4,5', enabled: false }));
  await step('schedule edit: unknown', () => api('PATCH', '/api/schedules/nope', { title: 'x' }));
  await step('schedules', () => api('GET', '/api/schedules'));
  const ran = (await step('schedule run', () => api('POST', `/api/schedules/${sch.id}/run`, {}))).body;
  if (!ran?.id) console.error('schedule run gave', JSON.stringify(ran).slice(0, 300));
  if (ran?.id) await until(async () => (await api('GET', `/api/sessions/${ran.id}`)).body.session.status === 'idle');
  if (ran?.id) await step('scheduled session', () => api('GET', `/api/sessions/${ran.id}`));
  await step('schedule detail', () => api('GET', `/api/schedules/${sch.id}`));
  await step('schedule detail: unknown', () => api('GET', '/api/schedules/nope'));
  // A schedule that keeps one board.
  const board = (await step('schedule: keep a board', () => api('POST', '/api/schedules', { title: 'Job board', projectId: project.id, prompt: 'find roles', days: [2], time: '09:00', tz: 'UTC', keepBoard: true }))).body;
  if (board?.id) {
    fs.mkdirSync(path.join(repo, 'boards'), { recursive: true });
    fs.writeFileSync(path.join(repo, 'boards', 'job-board.md'), '# Remote roles\n\nUpdated today\n\n- Acme backend · New\n- Beta API · New\n- Gamma infra\n');
    fs.utimesSync(path.join(repo, 'boards', 'job-board.md'), new Date('2026-01-02T00:00:00Z'), new Date('2026-01-02T00:00:00Z'));
    const r1 = (await step('board run', () => api('POST', `/api/schedules/${board.id}/run`, {}))).body;
    if (r1?.id) await until(async () => (await api('GET', `/api/sessions/${r1.id}`)).body.session.status === 'idle');
    await step('board in reports', async () => { const r = await api('GET', '/api/reports'); return { status: r.status, body: r.body.filter((x) => x.kind === 'board') }; });
    await step('board detail', () => api('GET', `/api/schedules/${board.id}`));
    await step('board: turn off', () => api('PATCH', `/api/schedules/${board.id}`, { keepBoard: false }));
    await step('board: delete', () => api('DELETE', `/api/schedules/${board.id}`));
  }
  // Recipes: saved prompts with blanks.
  await step('recipes: none', () => api('GET', '/api/recipes'));
  await step('recipe: no name', () => api('POST', '/api/recipes', { title: ' ', prompt: 'x' }));
  await step('recipe: unknown project', () => api('POST', '/api/recipes', { title: 'x', prompt: 'x', projectId: 'nope' }));
  const recipe = (await step('recipe add', () => api('POST', '/api/recipes', { title: 'Job hunt', prompt: 'Find 5 remote {role} jobs in {region}, {role} only', projectId: project.id }))).body;
  await step('recipe edit', () => api('PATCH', `/api/recipes/${recipe.id}`, { title: 'Jobs', projectId: null }));
  await step('recipe edit: unknown', () => api('PATCH', '/api/recipes/nope', { title: 'x' }));
  await step('recipes', () => api('GET', '/api/recipes'));
  await step('recipe delete', () => api('DELETE', `/api/recipes/${recipe.id}`));
  await step('recipe delete: again', () => api('DELETE', `/api/recipes/${recipe.id}`));
  // A watch: a schedule that runs when a page changes, with no days or time.
  await step('watch: bad address', () => api('POST', '/api/schedules', { title: 'Roles', projectId: project.id, prompt: 'tell me', watch: { url: 'jobs page' } }));
  await step('watch: bad hours', () => api('POST', '/api/schedules', { title: 'Roles', projectId: project.id, prompt: 'tell me', watch: { url: 'https://example.com/jobs', everyHours: 0 } }));
  const watch = (await step('watch add', () => api('POST', '/api/schedules', { title: 'Lagos roles', projectId: project.id, prompt: 'Tell me when a role in Lagos is posted', watch: { url: 'https://example.com/jobs' } }))).body;
  await step('watch: every 2 hours', () => api('PATCH', `/api/schedules/${watch.id}`, { watch: { url: 'https://example.com/jobs', everyHours: 2 } }));
  await step('watch: back to a time, missing it', () => api('PATCH', `/api/schedules/${watch.id}`, { watch: null, time: 'soon' }));
  await step('watch: back to a time', () => api('PATCH', `/api/schedules/${watch.id}`, { watch: null, days: [1], time: '08:00' }));
  await step('watch: delete', () => api('DELETE', `/api/schedules/${watch.id}`));
  await step('schedule delete', () => api('DELETE', `/api/schedules/${sch.id}`));
  await step('schedule delete: again', () => api('DELETE', `/api/schedules/${sch.id}`));
  await step('research project', () => api('POST', '/api/research', {}));
  await step('research project: again', () => api('POST', '/api/research', {}));

  // About me and the rules.
  await step('about: none yet', () => api('GET', '/api/about'));
  await step('about: include before written', () => api('PUT', '/api/about', { include: true }));
  await step('about: not text', () => api('PUT', '/api/about', { text: 5 }));
  await step('about: write', () => api('PUT', '/api/about', { text: '# About me\n\n## Who you are\n\nJosh\n' }));
  await step('about: switch off', () => api('PUT', '/api/about', { include: false }));
  await step('about: no draft', () => api('POST', '/api/about/draft', { action: 'save' }));
  await step('about: nothing to undo', () => api('POST', '/api/about/undo', {}));
  await step('about: from a cv', () => api('POST', '/api/about/from-cv', {}));
  await step('rules', () => api('GET', '/api/rules'));
  await step('can reach', () => api('GET', '/api/reach'));
  await step('browser', () => api('GET', '/api/browser'));
  await step('browser: sign out of nothing', () => api('POST', '/api/browser/sign-out', {}));
  await step('browser: sign out', () => api('POST', '/api/browser/sign-out', { site: 'example.com' }));
  await step('rules: set', () => api('PUT', '/api/rules', { key: 'send-email', value: 'ask' }));
  await step('rules: bad value', () => api('PUT', '/api/rules', { key: 'pay', value: 'maybe' }));
  await step('rules: no such rule', () => api('PUT', '/api/rules', { key: 'fly', value: 'never' }));

  // Spending: caps for unattended runs.
  await step('spending', () => api('GET', '/api/spending'));
  await step('spending: set', () => api('PUT', '/api/spending', { daily_cap: 7.555, run_cap: '3' }));
  await step('spending: zero', () => api('PUT', '/api/spending', { daily_cap: 0 }));
  await step('spending: not a number', () => api('PUT', '/api/spending', { run_cap: 'x' }));
  await step('spending: pause', () => api('PUT', '/api/spending', { paused: true }));
  await step('budget: not capped', () => api('POST', `/api/sessions/${s1.id}/budget`, { action: 'more' }));
  await step('budget: bad action', () => api('POST', `/api/sessions/${s1.id}/budget`, { action: 'x' }));
  await step('budget: stop', () => api('POST', `/api/sessions/${s1.id}/budget`, { action: 'stop' }));
  await step('budget: no session', () => api('POST', '/api/sessions/nope/budget', { action: 'stop' }));

  // The lab: units are manifests in git at HEAD, and the index is read-only.
  const git = (...a) => execFileSync('git', a, { cwd: repo, stdio: 'pipe', env: { ...process.env, GIT_AUTHOR_DATE: '2026-01-02T00:00:00Z', GIT_COMMITTER_DATE: '2026-01-02T00:00:00Z' } });
  const units = path.join(repo, '.bench', 'units');
  const types = path.join(repo, '.bench', 'types');
  fs.mkdirSync(units, { recursive: true });
  fs.mkdirSync(types, { recursive: true });
  const traderPath = path.join(units, 'hyperliquid-trader.yaml');
  fs.writeFileSync(traderPath, [
    'schema: bench/unit@1',
    'id: 01JQZ8V0M3X9K7C4T2R6B8N1DA',
    'kind: system',
    'stage: live',
    'name: Hyperliquid trader',
    'purpose: Trades perps on Hyperliquid.',
    'area: Money',
    'uses:',
    '  - vault',
    'parts:',
    '  trader:',
    '    kind: observed',
    '    says: The trader process.',
    '    match:',
    '      process: stream-trader/conformance',
    '',
  ].join('\n'));
  fs.writeFileSync(path.join(units, 'vault.yaml'), [
    'schema: bench/unit@1',
    'id: 01JQZ8V0M3X9K7C4T2R6B8N1DB',
    'kind: system',
    'stage: live',
    'name: Vault',
    'purpose: Holds the secrets.',
    '',
  ].join('\n'));
  fs.writeFileSync(path.join(types, 'fx-liquidity-node.yaml'), [
    'schema: bench/type@1',
    'name: fx-liquidity-node',
    'version: 1',
    'kind: system',
    'purpose: A node that watches liquidity.',
    'inputs:',
    '  pair:',
    '    says: The trading pair.',
    '    required: true',
    '',
  ].join('\n'));
  git('add', '-A');
  git('commit', '-qm', 'the lab manifests');
  await step('lab: reindex', () => api('POST', '/api/v1/index', {}));
  await step('lab: check now', () => api('POST', '/api/v1/check', {}));
  await step('lab: units', () => api('GET', '/api/v1/units'));
  await step('lab: units of a kind', () => api('GET', '/api/v1/units?kind=system'));
  await step('lab: units by search', () => api('GET', '/api/v1/units?q=trader'));
  await step('lab: unit by slug', () => api('GET', '/api/v1/units/hyperliquid-trader'));
  await step('lab: unit by id', () => api('GET', '/api/v1/units/01JQZ8V0M3X9K7C4T2R6B8N1DA'));
  await step('lab: unknown unit', () => api('GET', '/api/v1/units/nope'));
  await step('lab: types', () => api('GET', '/api/v1/types'));
  await step('lab: events', () => api('GET', '/api/v1/events'));
  await step('lab: events since the first', async () => {
    const all = (await api('GET', '/api/v1/events')).body.events || [];
    return api('GET', `/api/v1/events?since=${all[all.length - 1].id}`);
  });
  await step('lab: events of one unit', () => api('GET', '/api/v1/events?unit=vault'));
  await step('lab: unit schema', () => api('GET', '/api/v1/schema/unit'));
  await step('lab: type schema', () => api('GET', '/api/schema/type'));
  fs.writeFileSync(traderPath, fs.readFileSync(traderPath, 'utf8').replace('name: Hyperliquid trader', 'name: The trader'));
  git('add', '-A');
  git('commit', '-qm', 'rename the trader');
  await step('lab: reindex after a change', () => api('POST', '/api/v1/index', {}));
  await step('lab: changed events', () => api('GET', '/api/v1/events?kind=unit.changed'));
  await step('lab: the new name', () => api('GET', '/api/v1/units/hyperliquid-trader'));
  // Runbook notes: the Vault names no runbook, so the first note starts .bench/runbooks/vault.md
  // and reading the runbook falls back to it. The person's notes are signed with the repository's
  // git identity.
  await step('lab: runbook before a note', () => api('GET', '/api/v1/units/vault/runbook'));
  await step('lab: runbook note', () => api('POST', '/api/v1/units/vault/runbook/notes', { text: 'Checked the vault by hand; it answers.' }));
  await step('lab: second runbook note', () => api('POST', '/api/v1/units/vault/runbook/notes', { text: 'Nothing else to do.' }));
  await step('lab: runbook after notes', () => api('GET', '/api/v1/units/vault/runbook'));
  await step('lab: empty runbook note', () => api('POST', '/api/v1/units/vault/runbook/notes', { text: ' ' }));
  await step('lab: runbook note on an unknown unit', () => api('POST', '/api/v1/units/nope/runbook/notes', { text: 'x' }));
  await step('lab: note events', () => api('GET', '/api/v1/events?kind=operator.noted'));

  // Types: a Unit made from a type takes its promises and parts, with the inputs filled in.
  fs.writeFileSync(path.join(types, 'fx-quote-node.yaml'), [
    'schema: bench/type@1',
    'name: fx-quote-node',
    'version: 1',
    'kind: system',
    'purpose: Quotes one pair on one venue.',
    'inputs:',
    '  venue: { says: The venue., required: true }',
    '  within: { says: How old quotes may be., default: 10m }',
    'parts:',
    '  quoter:',
    '    kind: observed',
    '    says: Quotes on ${venue}.',
    '    match:',
    '      process: quoter --venue ${venue}',
    'promises:',
    '  quotes-fresh:',
    '    says: Quotes on ${venue} are fresh',
    '    check:',
    '      fresh:',
    '        file: quotes/${venue}.json',
    '        within: ${within}',
    '  quoter-up:',
    '    says: The quoter runs',
    '    check: { up: { part: quoter } }',
    'runbook_outline: [What it does, How to restart it]',
    '',
  ].join('\n'));
  git('add', '-A');
  git('commit', '-qm', 'a type with promises');
  await step('lab: reindex with a typed type', () => api('POST', '/api/v1/index', {}));
  // A created Unit has a fresh ULID and a new commit; both are masked so the step is stable.
  const masked = (r) => {
    const b = r.body || {};
    let s = JSON.stringify(r);
    if (b.id) s = s.split(b.id).join('<ulid>');
    if (b.commit) s = s.split(b.commit).join('<commit>');
    return JSON.parse(s);
  };
  let created;
  await step('lab: create a unit from a type', async () => {
    const r = await api('POST', '/api/v1/units', { project: 'repo', slug: 'simplex-quotes', name: 'Simplex quotes', area: 'Money',
      type: 'fx-quote-node@1', inputs: { venue: 'simplex' } });
    created = r.body;
    const v = masked(r);
    if (v.body) delete v.body.registry; // the full Unit is the next step
    return v;
  });
  await step('lab: the created files', () => ({
    manifest: fs.readFileSync(path.join(units, 'simplex-quotes.yaml'), 'utf8').split(created?.id || '-').join('<ulid>'),
    runbook: fs.readFileSync(path.join(repo, '.bench', 'runbooks', 'simplex-quotes.md'), 'utf8'),
    log: git('log', '-1', '--format=%s%n%an', '--name-only').toString(),
  }));
  await step('lab: the inherited shape', async () => {
    const r = await api('GET', '/api/v1/units/simplex-quotes');
    const u = r.body || {};
    // Observed state changes with the check loop's timing; the shape is what is compared.
    const strip = (list) => (list || []).map(({ state, ...rest }) => rest);
    return masked({ status: r.status, body: { id: u.id, stage: u.stage, type: u.type, valid: u.valid, problems: u.problems,
      declared: u.declared, parts: strip(u.parts), promises: strip(u.promises), manifest: u.manifest } });
  });
  await step('lab: create a plain unit', async () => {
    const r = await api('POST', '/api/v1/units', { project: 'repo', slug: 'scratch', name: 'Scratch', kind: 'resource',
      purpose: 'A place to try things.' });
    const v = masked(r);
    if (v.body) delete v.body.registry;
    return v;
  });
  await step('lab: create refuses a taken slug', () => api('POST', '/api/v1/units', { project: 'repo', slug: 'vault', name: 'Vault', kind: 'system' }));
  await step('lab: create refuses a missing input', () => api('POST', '/api/v1/units', { project: 'repo', slug: 'other-quotes', name: 'Other', type: 'fx-quote-node@1' }));
  // A Unit with no code: Bench makes a repository for it under the projects folder.
  await step('lab: create a unit with no code', async () => {
    const r = await api('POST', '/api/v1/units', { slug: 'notes', name: 'Notes', kind: 'resource', purpose: 'Notes with no code.' });
    const v = masked(r);
    if (v.body) delete v.body.registry;
    return v;
  });
  await step('lab: the managed repository', () => {
    const dir = path.join(root, 'projects', 'notes');
    const git2 = (...a) => { try { return execFileSync('git', ['-C', dir, ...a]).toString(); } catch (e) { return String(e.message); } };
    return { commits: git2('rev-list', '--count', 'HEAD').trim(), files: git2('ls-tree', '-r', '--name-only', 'HEAD'), subject: git2('log', '-1', '--format=%s').trim() };
  });
  // The spend action, gated by the Unit's daily cap and the lab's unattended caps.
  await step('lab: a spend by the person', () => api('POST', '/api/v1/units/vault/spend', { amount: 2.5, note: 'a test' }));
  await step('lab: a spend of nothing', () => api('POST', '/api/v1/units/vault/spend', { amount: 0 }));
  // Undoing a takeover (docs/SYSTEMS.md section 14b): refused, with why, when there is nothing to undo.
  await step('lab: takeover undo of an unknown unit', () => api('POST', '/api/v1/units/nope/parts/trader/takeover/undo', {}));
  await step('lab: takeover undo of an unknown part', () => api('POST', '/api/v1/units/hyperliquid-trader/parts/nope/takeover/undo', {}));
  await step('lab: takeover undo of a part never taken over', () => api('POST', '/api/v1/units/hyperliquid-trader/parts/trader/takeover/undo', {}));

  return out;
}

// --- run, compare with what is expected ---------------------------------------------------

const base = fs.mkdtempSync(path.join(os.tmpdir(), 'bench-conformance-'));
const root = path.join(base, 'go', 'data');
const repo = path.join(base, 'go', 'repo');
fs.mkdirSync(root, { recursive: true });
makeRepo(repo);
// A free port of its own, so two runs at once (two worktrees) never reach each other's server.
const port = await new Promise((resolve, reject) => {
  const probe = net.createServer();
  probe.once('error', reject);
  probe.listen(0, '127.0.0.1', () => { const p = probe.address().port; probe.close(() => resolve(p)); });
});
const srv = await start('go', root, port);
let got;
try {
  const steps = await scenario(srv, repo, root);
  const norm = normaliser(root, repo, path.join(base, 'go'));
  got = steps.map((s) => ({ name: s.name, value: norm(s.value) }));
} finally {
  srv.child.kill('SIGTERM');
  if (process.env.SHOW_LOG) console.log(`--- log\n${srv.log()}`);
}

if (update) {
  if (only) { console.log('--update records the whole scenario; run it without --only.'); process.exit(1); }
  fs.writeFileSync(expectedFile, JSON.stringify(got, null, 1) + '\n');
  console.log(`Recorded ${got.length} steps in ${path.relative(repoRoot, expectedFile)}.`);
  fs.rmSync(base, { recursive: true, force: true });
  process.exit(0);
}

const expected = JSON.parse(fs.readFileSync(expectedFile, 'utf8'));
let same = 0;
const diffs = [];
for (const b of got) {
  const a = expected.find((x) => x.name === b.name);
  const ja = JSON.stringify(a?.value, null, 1);
  const jb = JSON.stringify(b.value, null, 1);
  if (a && ja === jb) same++;
  else diffs.push({ name: b.name, want: a ? ja : 'undefined (a new step: record it with --update)', got: jb });
}
for (const d of diffs) {
  console.log(`\n✗ ${d.name}`);
  const la = d.want.split('\n');
  const lb = d.got.split('\n');
  let shown = 0;
  for (let i = 0; i < Math.max(la.length, lb.length) && shown < 12; i++) {
    if (la[i] !== lb[i]) {
      console.log(`  want: ${(la[i] ?? '').trim().slice(0, 160)}\n  got:  ${(lb[i] ?? '').trim().slice(0, 160)}`);
      shown++;
    }
  }
}
console.log(`\n${same} of ${got.length} steps match${diffs.length ? `; ${diffs.length} differ` : ''}.`);
fs.writeFileSync(path.join(base, 'results.json'), JSON.stringify(got, null, 1));
console.log(`Full results: ${path.join(base, 'results.json')}`);
if (!keep && !diffs.length) fs.rmSync(base, { recursive: true, force: true });
process.exit(diffs.length ? 1 : 0);
