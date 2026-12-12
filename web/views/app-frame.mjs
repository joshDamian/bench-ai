// An App inside Bench: a full-bleed frame under a thin bar (Design-brief.md, "App frame").
// The frame is the App's own origin, reached through the proxy with a fresh ticket, so the
// App cannot read Bench's token or another App's storage. The ticket is in the first URL and
// the proxy turns it into a cookie; a reload asks for a new one.
import { html, useEffect, useState } from '../lib.mjs';
import { api, useStore, ensureLab, findUnitIn } from '../api.mjs';
import { HealthDot, unitHref, promiseFact, worstPromise } from '../lab.mjs';

export function AppFrame({ unitRef: refId }) {
  const unit = useStore((s) => findUnitIn(s.lab, refId));
  const [open, setOpen] = useState(null);
  const [error, setError] = useState(null);
  const [nonce, setNonce] = useState(0);
  const [loaded, setLoaded] = useState(false);
  const [slow, setSlow] = useState(false);

  useEffect(() => ensureLab(), []);

  useEffect(() => {
    let live = true;
    setOpen(null);
    setError(null);
    setLoaded(false);
    setSlow(false);
    api
      .openUnit(refId)
      .then((r) => live && setOpen(r))
      .catch((e) => live && setError(e.message || String(e)));
    // An App that never sends its first byte is not "loading" forever; after twelve seconds
    // the frame gives way to what the promise last said, which is a fact.
    const t = setTimeout(() => live && setSlow(true), 12000);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [refId, nonce]);

  const name = open?.unit?.name || unit?.name || 'App';
  const down = error || (slow && !loaded);

  return html`
    <div class="app-frame">
      <div class="app-bar">
        <a class="btn ghost icon-only app-bar-back" href=${unit ? unitHref(unit) : '#/'} aria-label="Back">‹</a>
        <span class="app-bar-name"><${HealthDot} state=${unit?.state} /><span class="app-bar-title">${name}</span></span>
        ${!down ? html`<button class="btn ghost sm" type="button" onClick=${() => setNonce((n) => n + 1)}>Reload</button>` : null}
        ${open ? html`<a class="btn ghost sm" href=${open.url} target="_blank" rel="noopener noreferrer"><span class="app-bar-wide">Open in browser</span><span class="app-bar-narrow">Browser</span></a>` : null}
      </div>

      ${down
        ? html`<div class="app-down">
            <div class="app-down-card">
              <h2>The ${name} is not answering</h2>
              ${error ? html`<p class="muted">${error}</p>` : html`<p class="muted">${lastPromiseResult(unit)}</p>`}
              <div class="row">
                <button class="btn secondary" type="button" onClick=${() => setNonce((n) => n + 1)}>Try again</button>
                ${unit ? html`<a class="btn ghost" href=${unitHref(unit)}>Open the ${name}'s page</a>` : null}
              </div>
            </div>
          </div>`
        : !open
          ? html`<div class="app-loading muted">Opening…</div>`
          : html`<iframe
              class="app-iframe"
              title=${name}
              src=${open.url}
              onLoad=${() => setLoaded(true)}
              referrerpolicy="no-referrer"
            ></iframe>`}
    </div>
  `;
}

/** What the App's own promise last saw, for the frame's down state. */
function lastPromiseResult(unit) {
  const w = worstPromise(unit);
  if (!w) return 'Its own page could not be opened.';
  return `${w.says}: ${promiseFact(w)}.`;
}
