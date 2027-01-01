// The lockdown document that precedes every agent page in its sandboxed frame.
// The dashboard keeps the sign-in token in localStorage, so agent-written script
// must never share its origin: the iframe is sandboxed without allow-same-origin
// (opaque origin), and this prefix narrows what that opaque document may load.

const LIBRARY_HOSTS = 'https://cdnjs.cloudflare.com https://cdn.jsdelivr.net https://unpkg.com'

// A srcdoc document inherits the dashboard's CSP and adds this one; a leading
// meta lands in the implied head, before any agent markup, where it applies.
const POLICY = [
  // Nothing loads unless a directive below allows it.
  "default-src 'none'",
  // Inline script is the page itself; libraries come from three CDNs only.
  `script-src 'unsafe-inline' ${LIBRARY_HOSTS}`,
  `style-src 'unsafe-inline' ${LIBRARY_HOSTS}`,
  // Images are embedded in the page, never fetched.
  'img-src data: blob:',
  // System fonts only.
  "font-src 'none'",
  // No fetch, XHR, WebSocket or beacon: the page cannot send anything out.
  "connect-src 'none'",
  // WebRTC is outside connect-src. Browsers that know this directive refuse
  // peer connections; Chrome 156 ignores it, so there a STUN lookup still
  // reaches out, an accepted channel like the frame navigating itself.
  "webrtc 'block'",
  "media-src 'none'",
  "frame-src 'none'",
  "worker-src 'none'",
  "object-src 'none'",
  "form-action 'none'",
  // A <base> could redirect relative URLs of later markup.
  "base-uri 'none'",
].join('; ')

// Pre-injected Wayfind-aligned Visual Kit. Placed before agent markup so any
// agent <style> overrides it by cascade, and base element rules step aside when
// the page sets <html data-lorvik-ui="bare">.
const LORVIK_UI_STYLE = `<style id="lorvik-ui">
:root {
  color-scheme: light dark;
  --bg: #f3f4f7;
  --panel: #fdfdfe;
  --sunken: #e5e7ed;
  --fg: #1b1d26;
  --fg-2: #393c49;
  --muted: #5d6272;
  --line: #c4c8d4;
  --accent: #3b5bdb;
  --accent-fg: #fcfdff;
  --good: #1f8a4c;
  --bad: #c93b2b;
  --warn: #b7791f;
  --question: #9c2b6d;
  --radius: 4px;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #181a22;
    --panel: #252834;
    --sunken: #1e212b;
    --fg: #f3f4f7;
    --fg-2: #cfd2dc;
    --muted: #a6abb8;
    --line: #3e4252;
    --accent: #6b8afd;
    --accent-fg: #15171f;
    --good: #4cc38a;
    --bad: #f07365;
    --warn: #e5a93b;
    --question: #d975ae;
  }
}
:where(:root:not([data-lorvik-ui="bare"])) * { box-sizing: border-box; }
:where(:root:not([data-lorvik-ui="bare"]) body) {
  margin: 0;
  padding: 14px 4px 16px;
  overflow-x: auto;
  font: 14px/1.55 system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  color: var(--fg);
  background: var(--bg);
}
:where(:root:not([data-lorvik-ui="bare"])) :is(h1, h2, h3, h4) {
  margin: 1.15em 0 0.45em;
  line-height: 1.25;
  color: var(--fg);
  font-weight: 600;
}
:where(:root:not([data-lorvik-ui="bare"])) :is(h1, h2, h3, h4):first-child { margin-top: 0; }
:where(:root:not([data-lorvik-ui="bare"])) h1 { font-size: 1.25rem; }
:where(:root:not([data-lorvik-ui="bare"])) h2 { font-size: 1.05rem; }
:where(:root:not([data-lorvik-ui="bare"])) h3 { font-size: 0.95rem; }
:where(:root:not([data-lorvik-ui="bare"])) p { margin: 0.55em 0; color: var(--fg-2); }
:where(:root:not([data-lorvik-ui="bare"])) a { color: var(--accent); text-underline-offset: 2px; }
:where(:root:not([data-lorvik-ui="bare"])) code {
  font: 0.9em/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  background: var(--sunken);
  padding: 1px 5px;
  border-radius: var(--radius);
}
:where(:root:not([data-lorvik-ui="bare"])) pre {
  margin: 0.75em 0;
  padding: 12px;
  overflow-x: auto;
  background: var(--sunken);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
:where(:root:not([data-lorvik-ui="bare"])) pre code { background: transparent; padding: 0; }
:where(:root:not([data-lorvik-ui="bare"])) table {
  width: 100%;
  border-collapse: collapse;
  margin: 0.75em 0;
  font-size: 0.92rem;
}
:where(:root:not([data-lorvik-ui="bare"])) th,
:where(:root:not([data-lorvik-ui="bare"])) td {
  padding: 7px 10px;
  text-align: left;
  border-bottom: 1px solid var(--line);
}
:where(:root:not([data-lorvik-ui="bare"])) th {
  color: var(--muted);
  font-weight: 600;
  border-bottom: 2px solid var(--fg);
}
:where(:root:not([data-lorvik-ui="bare"])) hr {
  border: 0;
  border-top: 1px solid var(--line);
  margin: 16px 0;
}
:where(:root:not([data-lorvik-ui="bare"])) details {
  margin: 10px 0;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--panel);
  padding: 8px 12px;
}
:where(:root:not([data-lorvik-ui="bare"])) summary {
  cursor: pointer;
  font-weight: 600;
  color: var(--fg);
}
.lvk-lead {
  padding: 12px 14px;
  margin: 0 0 14px;
  font-size: 0.98rem;
  color: var(--fg);
  background: var(--panel);
  border: 1px solid var(--line);
  border-left: 3px solid var(--accent);
  border-radius: var(--radius);
}
.lvk-kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(130px, 1fr));
  gap: 10px;
  margin: 12px 0;
}
.lvk-kpi {
  padding: 10px 12px;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.lvk-kpi-value {
  display: block;
  font: 600 1.25rem/1.2 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  color: var(--fg);
}
.lvk-kpi-label {
  display: block;
  margin-top: 3px;
  font-size: 0.78rem;
  color: var(--muted);
}
.lvk-grid,
.lvk-options {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
  margin: 12px 0;
}
.lvk-card,
.lvk-option {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 14px;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.lvk-option.recommended {
  border: 2px solid var(--accent);
  background: color-mix(in srgb, var(--accent) 6%, var(--panel));
}
.lvk-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 7px;
  border-radius: var(--radius);
  font-size: 0.75rem;
  font-weight: 600;
  background: var(--sunken);
  color: var(--fg);
}
.lvk-badge.good { color: var(--good); background: color-mix(in srgb, var(--good) 14%, var(--panel)); }
.lvk-badge.bad { color: var(--bad); background: color-mix(in srgb, var(--bad) 14%, var(--panel)); }
.lvk-badge.warn { color: var(--warn); background: color-mix(in srgb, var(--warn) 16%, var(--panel)); }
.lvk-badge.accent { color: var(--accent); background: color-mix(in srgb, var(--accent) 14%, var(--panel)); }
.lvk-good,
.lvk-bad {
  margin: 0;
  padding: 6px 9px;
  border-radius: var(--radius);
  font-size: 0.88rem;
}
.lvk-good {
  border-left: 3px solid var(--good);
  background: color-mix(in srgb, var(--good) 9%, var(--panel));
}
.lvk-bad {
  border-left: 3px solid var(--bad);
  background: color-mix(in srgb, var(--bad) 9%, var(--panel));
}
.lvk-callout {
  margin: 12px 0;
  padding: 10px 12px;
  border: 1px solid var(--line);
  border-left: 3px solid var(--accent);
  border-radius: var(--radius);
  background: var(--panel);
}
.lvk-callout.good { border-left-color: var(--good); }
.lvk-callout.warn { border-left-color: var(--warn); }
.lvk-callout.bad { border-left-color: var(--bad); }
.lvk-flow {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin: 12px 0;
}
.lvk-step {
  padding: 8px 12px;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  font-weight: 500;
}
.lvk-arrow { color: var(--muted); font-weight: 600; }
.lvk-diagram {
  margin: 8px 0;
  padding: 10px;
  overflow-x: auto;
  background: var(--sunken);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.lvk-diagram svg {
  display: block;
  width: 100%;
  height: auto;
}
.lvk-caption {
  margin: 8px 0 0;
  font-size: 0.85rem;
  line-height: 1.5;
  color: var(--fg-2);
}
.lvk-caption strong { color: var(--fg); }
.lvk-svg-box { fill: var(--panel); stroke: var(--line); stroke-width: 1.5; }
.lvk-svg-box-accent { fill: color-mix(in srgb, var(--accent) 10%, var(--panel)); stroke: var(--accent); stroke-width: 1.75; }
.lvk-svg-box-good { fill: color-mix(in srgb, var(--good) 10%, var(--panel)); stroke: var(--good); stroke-width: 1.75; }
.lvk-svg-box-warn { fill: color-mix(in srgb, var(--warn) 12%, var(--panel)); stroke: var(--warn); stroke-width: 1.75; }
.lvk-svg-box-bad { fill: color-mix(in srgb, var(--bad) 10%, var(--panel)); stroke: var(--bad); stroke-width: 1.75; }
.lvk-svg-zone { fill: color-mix(in srgb, var(--fg) 3%, transparent); stroke: var(--muted); stroke-width: 1.5; stroke-dasharray: 6 4; }
.lvk-svg-zone-warn { fill: color-mix(in srgb, var(--warn) 7%, transparent); stroke: var(--warn); stroke-width: 1.5; stroke-dasharray: 6 4; }
.lvk-svg-label { fill: var(--fg); font-size: 12px; font-weight: 600; }
.lvk-svg-sub { fill: var(--muted); font-size: 12px; }
.lvk-svg-arrow { stroke: var(--muted); stroke-width: 1.75; fill: none; }
.lvk-svg-arrow-accent { stroke: var(--accent); stroke-width: 2; fill: none; }
.lvk-svg-arrow-warn { stroke: var(--warn); stroke-width: 2; stroke-dasharray: 5 3; fill: none; }
.lvk-rationale {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 8px;
  margin-top: 4px;
  border-top: 1px solid var(--line);
  font-size: 0.85rem;
  line-height: 1.45;
}
.lvk-win,
.lvk-neutral,
.lvk-hurt {
  margin: 0;
  color: var(--fg-2);
}
.lvk-win strong { color: var(--good); }
.lvk-neutral strong { color: var(--warn); }
.lvk-hurt strong { color: var(--bad); }
.lvk-matrix {
  margin: 12px 0;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--panel);
  overflow-x: auto;
}
.lvk-matrix table { margin: 0; }
.lvk-matrix [data-lorvik-why] { cursor: pointer; }
.lvk-matrix [data-lorvik-why].is-active {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
  background: color-mix(in srgb, var(--accent) 8%, var(--panel));
}
.lvk-matrix-why {
  padding: 9px 12px;
  border-top: 1px solid var(--line);
  background: var(--sunken);
  font-size: 0.84rem;
  color: var(--fg-2);
}
.lvk-bar {
  height: 7px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--muted) 22%, transparent);
  overflow: hidden;
  margin-top: 4px;
}
.lvk-bar-fill {
  height: 100%;
  border-radius: 999px;
  background: var(--accent);
}
.lvk-bar-fill.good { background: var(--good); }
.lvk-bar-fill.warn { background: var(--warn); }
.lvk-bar-fill.bad { background: var(--bad); }
.lvk-bar-fill.accent { background: var(--accent); }
.lvk-clauses {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 12px 0;
}
.lvk-clause {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px;
  padding: 10px 12px;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.lvk-clause-num {
  font: 600 0.82rem/1 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  color: var(--muted);
  min-width: 1.5em;
}
.lvk-clause-body {
  flex: 1 1 220px;
  color: var(--fg);
  font-weight: 500;
}
button[data-lorvik-flag] {
  padding: 4px 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: transparent;
  color: var(--fg);
  font: 600 0.8rem/1.2 inherit;
  cursor: pointer;
}
button[data-lorvik-flag]:hover {
  border-color: var(--warn);
  background: color-mix(in srgb, var(--warn) 12%, var(--panel));
}
button[data-lorvik-flag]:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.lvk-pick,
button[data-lorvik-choice] {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  margin-top: auto;
  padding: 7px 12px;
  border: 1px solid var(--accent);
  border-radius: var(--radius);
  background: var(--accent);
  color: var(--accent-fg);
  font: 500 0.86rem/1.2 inherit;
  cursor: pointer;
}
.lvk-pick:hover,
button[data-lorvik-choice]:hover {
  background: var(--fg);
  border-color: var(--fg);
  color: var(--panel);
}
.lvk-pick:focus-visible,
button[data-lorvik-choice]:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after { transition: none !important; animation: none !important; }
}
</style>`

// The only code of ours in the frame: it reports the document height so the
// parent can size the frame, forwards clicks on [data-lorvik-choice] and
// [data-lorvik-flag] to the parent without submitting anything, and updates
// .lvk-matrix-why textContent from [data-lorvik-why] cells. Avoids d.scrollHeight
// (which ratchets to the iframe viewport height) while accounting for collapsed
// bottom margins and root padding on bare pages.
const FRAME_SCRIPT = `<script>(function(){var d=document.documentElement;function s(){var b=document.body;var r=d.getBoundingClientRect();var h=r.height;if(b){var cs=getComputedStyle(b);var mt=parseFloat(cs.marginTop)||0;var mb=parseFloat(cs.marginBottom)||0;h=Math.max(h,Math.max(b.getBoundingClientRect().height,b.scrollHeight)+mt+mb);var le=b.lastElementChild;if(le){var lm=parseFloat(getComputedStyle(le).marginBottom)||0;h=Math.max(h,le.getBoundingClientRect().bottom-r.top+lm)}}parent.postMessage({lorvikPageHeight:Math.ceil(h)+4},'*')}addEventListener('load',function(){s();setTimeout(s,60)});var o=new ResizeObserver(s);addEventListener('DOMContentLoaded',function(){o.observe(d);if(document.body)o.observe(document.body)});addEventListener('click',function(e){var el=e.target&&e.target.closest?e.target:null;if(!el)return;var ch=el.closest('[data-lorvik-choice]');if(ch){var c=ch.getAttribute('data-lorvik-choice');if(c)parent.postMessage({lorvikPickChoice:c},'*');return}var fl=el.closest('[data-lorvik-flag]');if(fl){var f=fl.getAttribute('data-lorvik-flag');if(f)parent.postMessage({lorvikToggleFlag:f},'*');return}var wy=el.closest('[data-lorvik-why]');if(wy){var m=wy.closest('.lvk-matrix');if(m){var all=m.querySelectorAll('[data-lorvik-why]');for(var i=0;i<all.length;i++)all[i].classList.remove('is-active');wy.classList.add('is-active');var out=m.querySelector('.lvk-matrix-why');if(out)out.textContent=wy.getAttribute('data-lorvik-why')||''}}})})()</script>`

export const PAGE_FRAME_PREFIX = `<!DOCTYPE html><meta http-equiv="Content-Security-Policy" content="${POLICY}">${LORVIK_UI_STYLE}${FRAME_SCRIPT}`

export const PAGE_MIN_HEIGHT = 240
export const PAGE_MAX_HEIGHT = 4000
export const CHOICE_MAX_LENGTH = 200
export const FLAG_MAX_LENGTH = 64

const CONTROL_CHARS = /[\u0000-\u001f\u007f]/

export function pageSrcdoc(html: string): string {
  return PAGE_FRAME_PREFIX + html
}

/** The height a frame message reports, or null for anything but exactly { lorvikPageHeight: finite number }. */
export function reportedHeight(data: unknown): number | null {
  if (typeof data !== 'object' || data === null || Array.isArray(data)) return null
  const keys = Object.keys(data)
  if (keys.length !== 1 || keys[0] !== 'lorvikPageHeight') return null
  const h = (data as Record<string, unknown>).lorvikPageHeight
  if (typeof h !== 'number' || !Number.isFinite(h)) return null
  return Math.min(PAGE_MAX_HEIGHT, Math.max(PAGE_MIN_HEIGHT, Math.ceil(h)))
}

/** The choice a frame message picks, or null for anything but exactly { lorvikPickChoice: clean non-empty string }. */
export function reportedChoice(data: unknown): string | null {
  if (typeof data !== 'object' || data === null || Array.isArray(data)) return null
  const keys = Object.keys(data)
  if (keys.length !== 1 || keys[0] !== 'lorvikPickChoice') return null
  const raw = (data as Record<string, unknown>).lorvikPickChoice
  if (typeof raw !== 'string' || CONTROL_CHARS.test(raw)) return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > CHOICE_MAX_LENGTH) return null
  return trimmed
}

/** The flag id a frame message toggles, or null for anything but exactly { lorvikToggleFlag: clean non-empty string }. */
export function reportedFlag(data: unknown): string | null {
  if (typeof data !== 'object' || data === null || Array.isArray(data)) return null
  const keys = Object.keys(data)
  if (keys.length !== 1 || keys[0] !== 'lorvikToggleFlag') return null
  const raw = (data as Record<string, unknown>).lorvikToggleFlag
  if (typeof raw !== 'string' || CONTROL_CHARS.test(raw)) return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > FLAG_MAX_LENGTH) return null
  return trimmed
}

/** Resolves a short choice key (such as "B") against a question's declared choices when the match is unambiguous. */
export function matchChoice(picked: string, choices?: readonly string[]): string {
  const q = picked.trim()
  if (!q || !choices?.length) return q
  const exact = choices.find((c) => c === q)
  if (exact !== undefined) return exact
  const ql = q.toLowerCase()
  const exactCI = choices.find((c) => c.toLowerCase() === ql)
  if (exactCI !== undefined) return exactCI
  if (!q.includes(':')) {
    const prefixes = [`${ql}:`, `${ql})`, `${ql} -`]
    const hits = choices.filter((c) => {
      const cl = c.toLowerCase()
      return prefixes.some((p) => cl.startsWith(p))
    })
    if (hits.length === 1) return hits[0]!
  }
  return q
}

export function pageSize(bytes: number): string {
  return bytes < 1024 ? `${bytes} B` : bytes < 1024 * 1024 ? `${Math.floor(bytes / 1024)} KB` : `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
