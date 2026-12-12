// Home: the lab at a glance. The Systems and their promises, what needs the person, the
// Apps that open, and one place to say what they want next (Design-brief.md, "Home - the
// Lab"). Home replaces the projects grid as `#/`; the grid moved to `#/projects`.
import { html, useEffect, useRef, useState, sessionHref } from '../lib.mjs';
import { api, useStore, ensureLab, loadLab, getState } from '../api.mjs';
import { showToast } from '../components/toast.mjs';
import { ApprovalCard } from './session.mjs';
import { go } from './project.mjs';
import {
  HealthDot, HealthBadge, unitHref, kindLabel, needsAttention, unitFact, worstPromise,
  promiseFact, sinceSuffix, sinceWords, healthOf,
} from '../lab.mjs';

const toast = (e) => showToast(e.message || String(e), 'error');

const greeting = () => {
  const h = new Date().getHours();
  return h < 12 ? 'Morning' : h < 18 ? 'Afternoon' : 'Evening';
};

export function Lab() {
  const lab = useStore((s) => s.lab);
  const labError = useStore((s) => s.labError);
  const labLoading = useStore((s) => s.labLoading);
  const approvals = useStore((s) => s.approvals);
  const projects = useStore((s) => s.projects);

  useEffect(() => ensureLab(), []);
  // A live change that lands while the tab is hidden still leaves the cached snapshot stale;
  // coming back asks once rather than trusting a page that was not being read.
  useEffect(() => {
    const on = () => document.visibilityState === 'visible' && loadLab({ quiet: true });
    document.addEventListener('visibilitychange', on);
    return () => document.removeEventListener('visibilitychange', on);
  }, []);

  const units = (lab?.units || []).filter((u) => u.stage !== 'archived');
  const systems = units.filter((u) => u.kind === 'system');
  const apps = units.filter((u) => u.kind === 'app');
  const drafts = units.filter((u) => u.stage === 'draft');
  const live = systems.filter((u) => u.stage !== 'draft');
  const broken = live.reduce((n, u) => n + (u.counts?.broken || 0), 0);
  const badManifests = units.filter((u) => (u.problems || []).some((p) => p.level !== 'warning')).length;
  const machine = lab?.index?.machine || '';

  // Only a live System is a tile. A draft is not keeping promises yet, so it belongs in the
  // shorter Drafts rows below, where being unfinished is what the row says.
  const tiles = [...live].sort((a, b) => a.attention - b.attention || String(a.area || '').localeCompare(String(b.area || '')) || a.name.localeCompare(b.name));

  const summary = !lab
    ? ''
    : units.length === 0
      ? 'Nothing in the lab yet.'
      : [
          `${tiles.length} ${tiles.length === 1 ? 'System' : 'Systems'}`,
          `${drafts.length} ${drafts.length === 1 ? 'Draft' : 'Drafts'}`,
          `${apps.length} ${apps.length === 1 ? 'App' : 'Apps'}${machine ? ' on this machine' : ''}`,
        ].join(', ') +
        `. ${broken ? `${broken} ${broken === 1 ? 'promise' : 'promises'} broken.` : 'All promises kept.'}`;

  const needs = needsYou(live, approvals);
  const shown = needs.slice(0, 3);
  const more = needs.length - shown.length;

  if (lab && units.length === 0) return html`<${FirstRun} error=${labError} />`;

  return html`
    <div class="page lab-page">
      <header class="lab-hello">
        <h1>${greeting()}</h1>
        <p class="muted">${lab ? summary : 'Reading the lab…'}</p>
      </header>

      ${labError ? html`<div class="notice notice-bad">${labError}${lab?.index?.at ? html` <span class="muted">Showing the lab as it was ${sinceWords(lab.index.at)} ago.</span>` : null}</div>` : null}

      ${shown.length
        ? html`
            <section class="section">
              <div class="section-head"><h2>Needs you</h2><span class="badge badge-warn">${needs.length}</span></div>
              <div class="list needs-list">
                ${shown.map((n) => html`<${NeedRow} item=${n} key=${n.key} />`)}
              </div>
              ${more > 0 ? html`<a class="lab-more muted" href="#/inbox">${more} more in Inbox</a>` : null}
            </section>
          `
        : null}

      <section class="section">
        <div class="section-head">
          <h2>Systems</h2>
          ${lab ? html`<span class="muted">${tiles.length}</span>` : null}
        </div>
        ${!lab
          ? html`<p class="muted lab-reading">Reading the lab…</p>`
          : tiles.length
            ? html`<div class="lab-grid">${tiles.map((u) => html`<${SystemTile} unit=${u} key=${u.key} />`)}</div>`
            : html`<p class="muted">No live Systems yet. Say what you want below and Bench will set one up.</p>`}
      </section>

      ${apps.length
        ? html`
            <section class="section">
              <div class="section-head"><h2>Apps</h2><span class="muted">${apps.length}</span></div>
              <div class="lab-apps">${apps.map((u) => html`<${AppChip} unit=${u} key=${u.key} />`)}</div>
            </section>
          `
        : null}

      ${drafts.length
        ? html`
            <section class="section">
              <div class="section-head"><h2>Drafts</h2><span class="muted">${drafts.length}</span></div>
              <div class="list">
                ${drafts.map(
                  (u) => html`<a class="list-row lab-draft" href=${unitHref(u)} key=${u.key}>
                    <div class="list-row-main"><${HealthDot} state=${u.state} /><span class="row-title">${u.name}</span><span class="badge badge-neutral">Draft</span></div>
                    <div class="list-row-side muted">${unitFact(u)}</div>
                  </a>`
                )}
              </div>
            </section>
          `
        : null}

      <div class="lab-intent-band">
        <${IntentInput} hasProjects=${projects.length > 0} />
      </div>
    </div>
  `;
}

/** What needs a person now: broken promises, stopped parts, then approvals not already above. */
function needsYou(systems, approvals) {
  const rows = [];
  const sev = (p) => (p.severity === 'critical' ? 0 : p.severity === 'high' ? 1 : p.severity === 'medium' ? 2 : 3);
  const promises = [];
  for (const u of systems) {
    for (const p of u.promises || []) {
      if (p.state?.state === 'broken') promises.push({ u, p });
    }
  }
  promises.sort((a, b) => sev(a.p) - sev(b.p));
  for (const { u, p } of promises) {
    rows.push({
      key: `p-${u.key}-${p.name}`,
      kind: 'promise',
      unit: u,
      title: p.says || p.name,
      detail: `Broken: ${promiseFact(p)}`,
      when: sinceSuffix(p.state),
    });
  }
  for (const u of systems) {
    for (const p of u.parts || []) {
      if (p.state?.status !== 'down') continue;
      rows.push({
        key: `part-${u.key}-${p.name}`,
        kind: 'part',
        unit: u,
        title: `Part ${p.name} is not running`,
        detail: p.state?.detail || '',
        when: sinceSuffix(p.state),
      });
    }
  }
  for (const a of approvals) rows.push({ key: `a-${a.id}`, kind: 'approval', approval: a });
  return rows;
}

function NeedRow({ item }) {
  const sessions = useStore((s) => s.sessions);
  if (item.kind === 'approval') {
    const a = item.approval;
    const s = sessions.find((x) => x.id === a.session_id);
    if (!s) return null;
    return html`
      <div class="list-row need need-approval">
        <div class="need-main">
          <div class="need-title"><span class="hdot hdot-warn"></span><span class="row-title">${a.title || a.tool}</span></div>
          <div class="need-meta muted"><a href=${sessionHref(s)}>${s.title}</a></div>
        </div>
        <${ApprovalCard} approval=${a} />
      </div>
    `;
  }
  const u = item.unit;
  return html`
    <div class="list-row need">
      <div class="need-main">
        <div class="need-title"><${HealthDot} state=${item.kind === 'promise' ? 'broken' : 'at_risk'} /><span class="row-title">${item.title}</span></div>
        <div class="need-meta muted">
          <a href=${unitHref(u)}>${u.name}</a>${item.when ? html` · ${item.when}` : null}${item.detail ? html` · ${item.detail}` : null}
        </div>
      </div>
      <a class="btn sm" href=${unitHref(u)}>Open</a>
    </div>
  `;
}

function SystemTile({ unit }) {
  const w = worstPromise(unit);
  const fact = unitFact(unit);
  return html`
    <a class="lab-tile" href=${unitHref(unit)}>
      <div class="lab-tile-head"><${HealthDot} state=${unit.state} /><span class="lab-tile-name">${unit.name}</span>${unit.area ? html`<span class="lab-tile-area muted">${unit.area}</span>` : null}</div>
      <div class="lab-tile-purpose muted">${unit.purpose || kindLabel(unit.kind)}</div>
      <div class="lab-tile-fact ${w && w.state?.state !== 'kept' ? `fact-${healthOf(w.state?.state).tone}` : ''}">${fact}</div>
    </a>
  `;
}

function AppChip({ unit }) {
  const letter = (unit.name || '?').trim().charAt(0).toUpperCase();
  return html`
    <a class="lab-app" href=${`${unitHref(unit)}/open`}>
      <span class="lab-app-icon">${letter}<${HealthDot} state=${unit.state} /></span>
      <span class="lab-app-name">${unit.name}</span>
    </a>
  `;
}

function FirstRun({ error }) {
  return html`
    <div class="page lab-page">
      <div class="lab-first">
        <h1>Nothing in the lab yet</h1>
        <p class="muted">Systems are the things that keep running for you - a bot, a dashboard, a scheduled job. Say what you want and Bench will set it up, or ask it to find what already runs on this machine.</p>
        ${error ? html`<div class="notice notice-bad">${error}</div>` : null}
        <${IntentInput} hasProjects=${true} initial="Find what already runs on this machine and add it to the lab" large=${true} />
      </div>
    </div>
  `;
}

/**
 * The page's one filled control. It starts an Ask Bench session already told the lab, so
 * "stop the meme scanner" reaches a session that knows what the meme scanner is without
 * the person explaining it again.
 */
function IntentInput({ hasProjects, initial = '', large = false }) {
  const [text, setText] = useState(initial);
  const [busy, setBusy] = useState(false);
  const ref = useRef(null);

  useEffect(() => {
    // `/` or Cmd/Ctrl-K anywhere on Home puts the caret here. A slash typed into another
    // field is that field's business, so only a keystroke with nothing editable focused
    // is taken.
    const on = (e) => {
      const t = e.target;
      const editing = t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable);
      if (editing) return;
      if (e.key === '/' || ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k')) {
        e.preventDefault();
        ref.current?.focus();
      }
    };
    document.addEventListener('keydown', on);
    return () => document.removeEventListener('keydown', on);
  }, []);

  const submit = async (e) => {
    e?.preventDefault();
    const said = text.trim();
    if (!said || busy) return;
    setBusy(true);
    try {
      const s = await api.createSession({ prompt: labPrompt(said), title: said.length > 60 ? said.slice(0, 57) + '…' : said });
      setText('');
      go(`#/ask/${s.id}`);
    } catch (err) {
      setBusy(false);
      toast(err);
    }
  };

  return html`
    <form class="lab-intent ${large ? 'lab-intent-large' : ''}" onSubmit=${submit}>
      <input
        ref=${ref}
        class="lab-intent-input"
        placeholder="What do you want to do?"
        aria-label="What do you want to do?"
        value=${text}
        onInput=${(e) => setText(e.target.value)}
        autofocus=${large}
      />
      <button class="btn primary lab-intent-go" type="submit" disabled=${busy || !text.trim()}>${busy ? 'Starting…' : 'Start'}</button>
    </form>
    <div class="lab-intent-hint muted">${hasProjects ? 'A new session that can see the lab.' : 'Ask Bench, told what the lab looks like now.'}</div>
  `;
}

/** The lab in a sentence or two, for the session the input starts. */
export function labPrompt(said) {
  const lab = getState().lab;
  const units = (lab?.units || []).filter((u) => u.stage !== 'archived');
  if (!units.length) return said;
  const lines = units.slice(0, 60).map((u) => {
    const w = worstPromise(u);
    const state = w ? w.state?.state : u.state;
    const fact = state && state !== 'kept' ? `: ${promiseFact(w)}` : '';
    return `- ${u.name} (${kindLabel(u.kind).toLowerCase()}, ${u.stage}, ${healthOf(u.state).label.toLowerCase()}${fact})`;
  });
  return `The lab as Bench knows it now (${units.length} Units):\n${lines.join('\n')}\n\nThe person asks: ${said}`;
}
