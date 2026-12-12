// Shared reading of the lab's Units: what a health state is called, the one fact a tile or
// row says, how a link is addressed and who did an event. The Home view, the Unit view and
// the frame all use these, so the same promise cannot be "Broken" on one screen and
// "Not working" on another.
import { html, formatWhen } from './lib.mjs';

/** A promise's or a System's health in words, worst first for sorting. */
export const HEALTH = {
  broken: { label: 'Broken', tone: 'bad', rank: 0 },
  at_risk: { label: 'At risk', tone: 'warn', rank: 1 },
  unknown: { label: 'Not checked yet', tone: 'neutral', rank: 2 },
  recovering: { label: 'Recovering', tone: 'info', rank: 3 },
  kept: { label: 'Kept', tone: 'good', rank: 4 },
};

export const healthOf = (state) => HEALTH[state] || HEALTH.unknown;
export const needsAttention = (u) => !!u && (u.state === 'broken' || u.state === 'at_risk' || (u.problems || []).some((p) => p.level === 'error'));

/** The dot beside a System's name. The colour is a short read; the words are on the row. */
export function HealthDot({ state, title }) {
  const h = healthOf(state);
  return html`<span class="hdot hdot-${h.tone}" title=${title || h.label}></span>`;
}

/** A state chip, beside a promise's sentence or a System's name. */
export function HealthBadge({ state }) {
  const h = healthOf(state);
  return html`<span class="badge badge-${h.tone === 'neutral' ? 'neutral' : h.tone}">${h.label}</span>`;
}

/** Where a Unit lives. The id is exact; the slug is the fallback for a manifest without one. */
export const unitHref = (u) => `#/u/${encodeURIComponent(u.id || u.slug)}`;

export const kindLabel = (kind) => ({ system: 'System', app: 'App', resource: 'Resource' })[kind] || 'Unit';

/** The promise whose failure matters most: broken before at risk before unknown. */
export function worstPromise(u) {
  let worst = null;
  for (const p of u.promises || []) {
    const state = p.state?.state || 'unknown';
    if (!worst || healthOf(state).rank < healthOf(worst.state?.state || 'unknown').rank) worst = p;
  }
  return worst;
}

/** That promise's own result, in the words the check wrote, or its sentence when it has none. */
export function promiseFact(p) {
  const r = p?.state?.result;
  const said = String(r?.summary || '').trim();
  if (said) return said.replace(/\.$/, '');
  return String(p?.says || p?.name || 'No result yet');
}

const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;

/**
 * One line about a Unit, for a tile or a row: the worst promise in words when it is not
 * kept, else what its parts are doing. A draft with neither says so rather than "0 parts".
 */
export function unitFact(u) {
  const problems = (u.problems || []).filter((p) => p.level !== 'warning');
  if (problems.length) return `Manifest has ${count(problems.length, 'problem', 'problems')}`;
  const w = worstPromise(u);
  const state = w?.state?.state || 'unknown';
  if (w && state !== 'kept') {
    const prefix = state === 'broken' ? 'Broken' : state === 'at_risk' ? 'At risk' : state === 'recovering' ? 'Recovering' : '';
    return `${prefix ? prefix + ': ' : ''}${promiseFact(w)}`;
  }
  const parts = u.counts?.parts || 0;
  if (!parts) return w ? 'All promises kept' : 'No parts or promises yet';
  const up = u.counts?.parts_up || 0;
  return up >= parts ? `${count(parts, 'part', 'parts')}, all running` : `${up} of ${count(parts, 'part', 'parts')} running`;
}

/** How old something is, in days or hours, for a row that says "since". */
export function sinceWords(iso) {
  const t = Date.parse(iso || '');
  if (Number.isNaN(t)) return '';
  const s = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h}h`;
  const d = Math.floor(h / 24);
  return `${d} days`;
}

/** "since 12 days" when a promise or a part stopped being kept, or nothing when it is fine. */
export const sinceSuffix = (state) => (state?.since && state?.state && state.state !== 'kept' ? `since ${sinceWords(state.since)}` : '');

const PART_STATE = { up: 'Running', down: 'Stopped', unknown: 'Unknown' };
export const partStateLabel = (status) => PART_STATE[status] || status || 'Unknown';

/** The run facts a part row shows in mono: pid and uptime, a schedule, a port. */
export function partFacts(p) {
  const out = [];
  const st = p.state || {};
  if (st.pid) out.push(`pid ${st.pid}`);
  if (st.since && st.status === 'up') out.push(`up ${sinceWords(st.since)}`);
  if (p.every) out.push(`every ${p.every}`);
  if (p.cron) out.push(p.cron);
  if (p.listen) out.push(`on ${p.listen}`);
  if (p.port) out.push(`port ${p.port}`);
  return out.join(', ');
}

/** Who did an event: Bench itself, the person, or the agent in a named session. */
export function actorLabel(ev, sessions = []) {
  switch (ev.actor_kind) {
    case 'person':
      return 'you';
    case 'agent': {
      const s = sessions.find((x) => x.id === ev.actor_id);
      return s ? `agent in ${s.title}` : 'an agent';
    }
    case 'worker':
      return 'a worker';
    default:
      return 'Bench';
  }
}

/**
 * Events newest first, grouped under the day they happened. The lab's clock is ISO; a
 * person reads a day, not a timestamp, so the heading is the day and each row its time.
 */
export function groupEvents(events) {
  const groups = [];
  for (const ev of events) {
    const d = new Date(ev.at);
    if (Number.isNaN(d.getTime())) continue;
    const key = d.toDateString();
    let g = groups[groups.length - 1];
    if (!g || g.key !== key) groups.push((g = { key, at: ev.at, events: [] }));
    g.events.push(ev);
  }
  return groups;
}

export function dayLabel(iso, now = Date.now()) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const today = new Date(now);
  const midnight = new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime();
  if (d.getTime() >= midnight) return 'Today';
  if (d.getTime() >= midnight - 86400000) return 'Yesterday';
  return d.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
}

export const clock = (iso) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
};

export { formatWhen };
