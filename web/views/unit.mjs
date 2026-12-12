// One Unit, whole: promises, parts, the links between Units, what happened to it, and the
// manifest as committed (Design-brief.md, "System and App"). It is the place Home sends a
// person when a tile says something is wrong.
import { html, useEffect, useState } from '../lib.mjs';
import { api, useStore, ensureLab, findUnitIn, watchLab } from '../api.mjs';
import { showToast } from '../components/toast.mjs';
import { go } from './project.mjs';
import {
  HealthDot, HealthBadge, healthOf, unitHref, kindLabel, promiseFact,
  sinceSuffix, partStateLabel, partFacts, actorLabel, groupEvents, dayLabel, clock,
} from '../lab.mjs';

const toast = (e) => showToast(e.message || String(e), 'error');
const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'parts', label: 'Parts' },
  { id: 'history', label: 'History' },
  { id: 'manifest', label: 'Manifest' },
];

export function UnitView({ unitRef: refId, tab: asked }) {
  const tab = TABS.some((t) => t.id === asked) ? asked : 'overview';
  const snapshot = useStore((s) => findUnitIn(s.lab, refId));
  const [unit, setUnit] = useState(snapshot || null);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(!snapshot);

  useEffect(() => {
    ensureLab();
    let live = true;
    setLoading(!unit);
    api
      .unit(refId)
      .then((u) => {
        if (!live) return;
        setUnit(u);
        setError(null);
        setLoading(false);
      })
      .catch((e) => {
        if (!live) return;
        setError(e.message || String(e));
        setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [refId]);

  // The snapshot paints the header at once; a live event for this Unit makes the open page
  // current without a reload. The read below is the one that carries the full manifest when
  // the snapshot came from an older client's cache.
  useEffect(() => {
    if (!unit?.id) return;
    return watchLab((ev) => {
      if (ev.unit_id !== unit.id && ev.unit_id !== unit.key) return;
      api.unit(refId).then((u) => setUnit(u)).catch(() => {});
    });
  }, [refId, unit?.id, unit?.key]);

  if (!unit && error) {
    return html`<div class="page unit-page">
      <div class="empty-card">
        <h2>No such System or App</h2>
        <p class="muted">${error}</p>
        <a class="btn" href="#/">Back to the Lab</a>
      </div>
    </div>`;
  }
  if (!unit) return html`<div class="page unit-page"><p class="muted">Reading…</p></div>`;

  const isApp = unit.kind === 'app' && unit.declared?.open;
  const problems = unit.problems || [];

  return html`
    <div class="page unit-page">
      <header class="page-header unit-head">
        <div class="unit-head-main">
          <div class="unit-name-row">
            <${HealthDot} state=${unit.state} />
            <h1>${unit.name}</h1>
            <span class="badge badge-neutral">${kindLabel(unit.kind)}</span>
            ${unit.stage === 'draft' ? html`<span class="badge badge-warn">Draft</span>` : null}
            ${unit.area ? html`<span class="badge badge-neutral">${unit.area}</span>` : null}
          </div>
          <p class="muted unit-purpose">${unit.purpose || ''}</p>
        </div>
        ${isApp
          ? html`<a class="btn primary unit-primary" href=${`${unitHref(unit)}/open`}>Open</a>`
          : html`<button class="btn primary unit-primary" type="button" onClick=${() => askAbout(unit)}>Ask about this</button>`}
      </header>

      ${problems.length ? html`<div class="notice ${problems.some((p) => p.level !== 'warning') ? 'notice-bad' : 'notice-warn'}">
        <strong>Manifest has ${problems.length} problem${problems.length === 1 ? '' : 's'}</strong>
        <ul class="unit-problems">${problems.map((p, i) => html`<li key=${i}><code>${p.path || 'manifest'}</code> ${p.message}</li>`)}</ul>
      </div>` : null}

      <nav class="unit-tabs" aria-label="Unit sections">
        ${TABS.map((t) => html`<a key=${t.id} href=${`${unitHref(unit)}${t.id === 'overview' ? '' : `/${t.id}`}`} class=${tab === t.id ? 'on' : ''} aria-current=${tab === t.id ? 'page' : null}>${t.label}</a>`)}
      </nav>

      ${error ? html`<div class="notice notice-bad">${error}</div>` : null}

      ${tab === 'overview' ? html`<${Overview} unit=${unit} loading=${loading} />` : null}
      ${tab === 'parts' ? html`<${Parts} unit=${unit} all=${true} />` : null}
      ${tab === 'history' ? html`<${History} unit=${unit} />` : null}
      ${tab === 'manifest' ? html`<${Manifest} unit=${unit} />` : null}
    </div>
  `;
}

function Overview({ unit, loading }) {
  const promises = unit.promises || [];
  const parts = unit.parts || [];
  const first = parts.slice(0, 6);
  return html`
    <section class="section">
      <div class="section-head"><h2>Promises</h2><span class="muted">${promises.length}</span></div>
      ${!promises.length
        ? html`<p class="muted unit-none">No promises yet. A promise is a sentence and a check, like <em>Rates are less than 10 minutes old</em>.</p>`
        : html`<div class="list">
            ${promises.map((p) => {
              const state = p.state?.state || 'unknown';
              return html`<div class="list-row promise-row" key=${p.name}>
                <div class="promise-main">
                  <div class="promise-says">${p.says || p.name}</div>
                  <div class="promise-result muted">${promiseFact(p)}${sinceSuffix(p.state) ? html` · ${sinceSuffix(p.state)}` : null}</div>
                </div>
                <${HealthBadge} state=${state} />
              </div>`;
            })}
          </div>`}
    </section>

    <section class="section">
      <div class="section-head">
        <h2>Parts</h2><span class="muted">${parts.length}</span>
        ${parts.length > first.length ? html`<a class="lab-more" href=${`${unitHref(unit)}/parts`}>All ${parts.length}</a>` : null}
      </div>
      ${!parts.length
        ? html`<p class="muted unit-none">No parts. A resource can be only what other Units read.</p>`
        : html`<div class="list">${first.map((p) => html`<${PartRow} part=${p} key=${p.name} />`)}</div>`}
    </section>

    <${Links} unit=${unit} />
    ${unit.root || unit.path ? html`<footer class="unit-foot muted mono-sm">${unit.root || ''}${unit.root && unit.path ? '/' : ''}${unit.path || ''}${unit.commit ? ` · ${String(unit.commit).slice(0, 10)}` : ''}</footer>` : null}
  `;
}

function Parts({ unit, all }) {
  const parts = unit.parts || [];
  return html`
    <section class="section">
      <div class="section-head"><h2>Parts</h2><span class="muted">${parts.length}</span></div>
      ${!parts.length
        ? html`<p class="muted unit-none">No parts declared.</p>`
        : html`<div class="list">${parts.map((p) => html`<${PartRow} part=${p} key=${p.name} />`)}</div>`}
      <footer class="unit-foot muted mono-sm">${unit.root || ''}${unit.root && unit.path ? '/' : ''}${unit.path || ''}${unit.commit ? ` · ${String(unit.commit).slice(0, 10)}` : ''}</footer>
    </section>
  `;
}

function PartRow({ part }) {
  const status = part.state?.status || 'unknown';
  const facts = partFacts(part);
  return html`
    <div class="list-row part-row">
      <div class="part-main">
        <div class="part-name"><span class="hdot ${status === 'up' ? 'hdot-good' : status === 'down' ? 'hdot-bad' : 'hdot-neutral'}"></span><span class="row-title">${part.name}</span><span class="badge badge-neutral">${part.kind || 'part'}</span></div>
        ${part.says ? html`<div class="part-says muted">${part.says}</div>` : null}
        ${facts ? html`<div class="part-facts mono-sm muted">${facts}</div>` : null}
      </div>
      <div class="part-status muted">${partStateLabel(status)}</div>
    </div>
  `;
}

function Links({ unit }) {
  const links = unit.links || {};
  const uses = links.uses || [];
  const apps = links.apps || [];
  if (!uses.length && !apps.length && !links.owner) return null;
  return html`
    <section class="section unit-links">
      <div class="unit-link-group">
        <h3>Uses</h3>
        ${uses.length ? html`<div class="chip-row">${uses.map((l) => html`<${LinkChip} link=${l} key=${l.ref} />`)}</div>` : html`<span class="muted">Nothing</span>`}
      </div>
      <div class="unit-link-group">
        <h3>Used by</h3>
        ${links.owner && links.owner.found
          ? html`<div class="chip-row"><${LinkChip} link=${links.owner} /></div>`
          : html`<span class="muted">Nothing</span>`}
      </div>
      <div class="unit-link-group">
        <h3>Apps</h3>
        ${apps.length ? html`<div class="chip-row">${apps.map((l) => html`<${LinkChip} link=${l} app=${true} key=${l.ref} />`)}</div>` : html`<span class="muted">Nothing</span>`}
      </div>
    </section>
  `;
}

function LinkChip({ link, app }) {
  const snap = useStore((s) => findUnitIn(s.lab, link.id || link.slug));
  const state = snap?.state || 'unknown';
  if (!link.found) return html`<span class="link-chip missing" title="Not in the lab"><span class="hdot hdot-bad"></span>${link.ref}</span>`;
  return html`<a class="link-chip" href=${unitHref(link)}><${HealthDot} state=${state} />${link.name || link.ref}${app ? html`<span class="link-chip-kind">${kindLabel(link.kind)}</span>` : null}</a>`;
}

function History({ unit }) {
  const sessions = useStore((s) => s.sessions);
  const [events, setEvents] = useState([]);
  const [next, setNext] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const read = (before) =>
    api
      .unitEvents({ unit: unit.id || unit.slug, limit: 50, before })
      .then((r) => {
        setEvents((old) => (before ? [...old, ...(r.events || [])] : r.events || []));
        setNext(r.next_before || null);
        setLoading(false);
      })
      .catch((e) => {
        setError(e.message || String(e));
        setLoading(false);
      });

  useEffect(() => {
    setEvents([]);
    setNext(null);
    setLoading(true);
    read();
  }, [unit.id, unit.slug]);

  useEffect(
    () =>
      watchLab((ev) => {
        if (ev.unit_id !== unit.id && ev.unit_id !== unit.key) return;
        setEvents((old) => (old.some((e) => e.id === ev.id) ? old : [ev, ...old]));
      }),
    [unit.id, unit.key]
  );

  if (loading) return html`<p class="muted">Reading…</p>`;
  if (error) return html`<div class="notice notice-bad">${error}</div>`;
  if (!events.length) return html`<p class="muted unit-none">No events yet. Indexing and the first check will write here.</p>`;

  return html`
    <section class="section">
      ${groupEvents(events).map(
        (g) => html`<div class="history-day" key=${g.key}>
          <h2 class="history-day-head">${dayLabel(g.at)}</h2>
          <div class="list history-list">
            ${g.events.map(
              (ev) => html`<div class="list-row history-row ${ev.caused_by ? 'caused' : ''}" key=${ev.id}>
                <span class="history-time mono-sm muted">${clock(ev.at)}</span>
                <div class="history-main">
                  <div class="row-title">${ev.summary || ev.kind}</div>
                  <div class="muted history-actor">${eventKindWords(ev.kind)} · ${actorLabel(ev, sessions)}</div>
                </div>
              </div>`
            )}
          </div>
        </div>`
      )}
      ${next ? html`<button class="btn secondary" type="button" onClick=${() => { setLoading(true); read(next); }}>Older</button>` : null}
    </section>
  `;
}

const eventKindWords = (kind) => {
  const [family, what] = String(kind).split('.');
  const f = { promise: 'Promise', part: 'Part', unit: 'Unit', approval: 'Approval' }[family] || family;
  return `${f} ${String(what || '').replace(/_/g, ' ')}`;
};

function Manifest({ unit }) {
  const problems = unit.problems || [];
  return html`
    <section class="section">
      ${problems.length
        ? html`<div class="notice ${problems.some((p) => p.level !== 'warning') ? 'notice-bad' : 'notice-warn'}">
            <ul class="unit-problems">${problems.map((p, i) => html`<li key=${i}><code>${p.path || 'manifest'}</code> ${p.message}</li>`)}</ul>
          </div>`
        : null}
      <pre class="manifest-yaml mono-sm">${unit.manifest || '# The manifest text was not indexed by this server.\n' + JSON.stringify(unit.declared || {}, null, 2)}</pre>
      <footer class="unit-foot muted mono-sm">${[unit.root && unit.path ? `${unit.root}/${unit.path}` : unit.path, unit.commit && String(unit.commit).slice(0, 10)].filter(Boolean).join(' · ')}</footer>
    </section>
  `;
}

/** Starts an Ask Bench session told this Unit's manifest, promise states and recent events. */
async function askAbout(unit) {
  let events = [];
  try {
    const r = await api.unitEvents({ unit: unit.id || unit.slug, limit: 20 });
    events = r.events || [];
  } catch {
    /* the session is still worth starting without them */
  }
  const promises = (unit.promises || []).map((p) => `- ${p.says || p.name}: ${healthOf(p.state?.state).label.toLowerCase()}`).join('\n') || '- none yet';
  const recent = events
    .map((e) => `- ${e.at} ${e.summary || e.kind}`)
    .join('\n') || '- none yet';
  const prompt = [
    `The person is asking about the Bench Unit "${unit.name}" (${kindLabel(unit.kind).toLowerCase()}, ${unit.stage}).`,
    '',
    `Its manifest as committed:\n\`\`\`yaml\n${unit.manifest || JSON.stringify(unit.declared || {}, null, 2)}\n\`\`\``,
    '',
    `Its promises now:\n${promises}`,
    '',
    `Its recent events:\n${recent}`,
    '',
    `The repository is at ${unit.root || '.'}${unit.path ? ` and the manifest is ${unit.path}` : ''}. Start by reading the runbook if the manifest names one, then answer about this Unit.`,
  ].join('\n');
  try {
    const s = await api.createSession({ prompt, title: `About ${unit.name}` });
    go(`#/ask/${s.id}`);
  } catch (e) {
    toast(e);
  }
}
