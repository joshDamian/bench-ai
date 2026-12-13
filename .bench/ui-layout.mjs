#!/usr/bin/env node
// ui-layout: checks element bounds read from a running app against R9 and R10
// (docs/UI-RULES.md). No dependencies.
//
//   node .bench/ui-layout.mjs [--json] [--emit] [--screen NAME] [--allow-missing ID]...
//        [--android DUMP.xml]... [FILE|DIR]...
//
// A layout file is {"screen","width","height","elements":[{id,x,y,w,h,text,clipped?,lines?}]}
// in the device's own units, top-left origin. --android converts `adb shell uiautomator dump`
// XML (resource-id is the testTag, bounds "[x1,y1][x2,y2]" in pixels, screen size from the
// root node). A DIR contributes its *.json layouts and *.xml dumps. --emit prints the
// converted layout instead of checking it.
// Exit: 0 passed, 1 a defect, 2 could not look.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const REQUIRED = {
  home: ['home.header', 'home.search', 'home.settings', 'home.apps', 'home.automations', 'home.composer'],
  system: ['system.back', 'system.menu', 'system.state', 'system.primary', 'system.health', 'system.composer'],
  conversations: ['conversations.list'],
}
const PREFIXES = ['home.', 'system.', 'conversations.']
const ONE_LINE = /\.(primary|action|button|allow|deny|reopen)$/

const isEssential = id => PREFIXES.some(p => id.startsWith(p)) && !id.endsWith('.composer')
const isComposer = id => PREFIXES.some(p => id.startsWith(p)) && id.endsWith('.composer')

function intersects(a, b) {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
}

export function checkLayout(layout, opts = {}) {
  const defects = []
  const bad = (id, rule, message) => defects.push({ id, rule, message })
  const { width: W, height: H } = layout
  if (!(W > 0 && H > 0) || !Array.isArray(layout.elements)) throw new Error('layout needs width, height and elements')
  const els = layout.elements.map(e => ({ ...e, x: +e.x, y: +e.y, w: +e.w, h: +e.h }))
  const composers = els.filter(e => isComposer(e.id))
  const allowMissing = new Set(opts.allowMissing || [])

  for (const id of REQUIRED[layout.screen] || [])
    if (!els.some(e => e.id === id) && !allowMissing.has(id)) bad(id, 'R9', 'is missing from the screen')

  for (const e of els) {
    if ([e.x, e.y, e.w, e.h].some(n => !Number.isFinite(n))) { bad(e.id, 'R9', 'has no usable bounds'); continue }
    if (isEssential(e.id)) {
      if (e.w <= 0 || e.h <= 0) bad(e.id, 'R9', `is not visible (size ${e.w}x${e.h})`)
      else if (e.x < 0 || e.y < 0 || e.x + e.w > W || e.y + e.h > H) {
        const below = e.y + e.h > H
        bad(e.id, 'R9', `is not fully inside the first screen: x ${e.x}..${e.x + e.w}, y ${e.y}..${e.y + e.h}, screen ${W}x${H}${below ? ' (below the fold)' : ''}`)
      }
      // An element that is part of the composer (its Start button, say) declares it with
      // "part_of": "<composer id>" and must lie inside it; anything else the composer touches is covered.
      for (const c of composers) {
        if (e.part_of === c.id) {
          if (!(e.x >= c.x && e.y >= c.y && e.x + e.w <= c.x + c.w && e.y + e.h <= c.y + c.h)) bad(e.id, 'R9', `says it is part of ${c.id} but lies outside it`)
        } else if (intersects(e, c)) bad(e.id, 'R9', `is covered by ${c.id} (y ${c.y}..${c.y + c.h})`)
      }
    } else if (isComposer(e.id) && (e.w <= 0 || e.h <= 0)) bad(e.id, 'R9', 'is not visible')
    if (e.clipped === true || e.truncated === true) bad(e.id, 'R10', `text is clipped${e.text ? `: "${e.text}"` : ''}`)
    if (ONE_LINE.test(e.id) && Number(e.lines) > 1) bad(e.id, 'R10', `label wraps to ${e.lines} lines: a button label is one line`)
  }
  return defects
}

const decode = s => s.replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&lt;/g, '<').replace(/&gt;/g, '>')
  .replace(/&#(\d+);/g, (_, n) => String.fromCodePoint(+n)).replace(/&#x([0-9a-f]+);/gi, (_, n) => String.fromCodePoint(parseInt(n, 16))).replace(/&amp;/g, '&')

export function fromUiautomator(xml, screenName) {
  const start = xml.indexOf('<hierarchy')
  if (start < 0) throw new Error('not a uiautomator dump (no <hierarchy>)')
  const nodes = []
  for (const m of xml.slice(start).matchAll(/<node\b([^>]*?)\/?>/g)) {
    const attrs = {}
    for (const a of m[1].matchAll(/([\w:-]+)="([^"]*)"/g)) attrs[a[1]] = decode(a[2])
    const b = /\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]/.exec(attrs.bounds || '')
    if (b) nodes.push({ attrs, x1: +b[1], y1: +b[2], x2: +b[3], y2: +b[4] })
  }
  if (!nodes.length) throw new Error('the dump has no nodes with bounds')
  const root = nodes[0]
  const elements = []
  for (const n of nodes) {
    const id = (n.attrs['resource-id'] || '').replace(/^.*:id\//, '')
    if (!PREFIXES.some(p => id.startsWith(p))) continue
    elements.push({ id, x: n.x1, y: n.y1, w: n.x2 - n.x1, h: n.y2 - n.y1, text: n.attrs.text || n.attrs['content-desc'] || '' })
  }
  const screen = screenName || (elements[0] ? elements[0].id.split('.')[0] : 'unknown')
  return { screen, width: root.x2 - root.x1, height: root.y2 - root.y1, elements }
}

function collect(args) {
  const items = []
  for (const a of args) {
    let st
    try { st = fs.statSync(a.path) } catch (e) { throw new Error(`cannot read ${a.path}`) }
    if (st.isDirectory()) {
      for (const f of fs.readdirSync(a.path).sort()) {
        if (f.endsWith('.json')) items.push({ path: path.join(a.path, f), android: false })
        else if (f.endsWith('.xml')) items.push({ path: path.join(a.path, f), android: true })
      }
    } else items.push({ path: a.path, android: a.android || a.path.endsWith('.xml') })
  }
  return items
}

function main(argv) {
  const opts = { json: false, emit: false, screen: null, allowMissing: [], args: [] }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a === '--json') opts.json = true
    else if (a === '--emit') opts.emit = true
    else if (a === '--screen') opts.screen = argv[++i]
    else if (a === '--allow-missing') opts.allowMissing.push(argv[++i])
    else if (a === '--android') opts.args.push({ path: argv[++i], android: true })
    else if (a === '-h' || a === '--help') { console.log('usage: ui-layout.mjs [--json] [--emit] [--screen NAME] [--allow-missing ID] [--android DUMP.xml] [FILE|DIR]...'); return 0 }
    else if (a.startsWith('--')) { console.error(`ui-layout: unknown option ${a}`); return 2 }
    else opts.args.push({ path: a })
  }
  let items
  try {
    items = collect(opts.args)
    if (!items.length) throw new Error('no layout files given or found')
  } catch (e) { console.error(`ui-layout: could not look: ${e.message}`); return 2 }

  const results = []
  for (const it of items) {
    try {
      const text = fs.readFileSync(it.path, 'utf8')
      const layout = it.android ? fromUiautomator(text, opts.screen) : JSON.parse(text)
      if (opts.screen && !it.android) layout.screen = opts.screen
      if (opts.emit) { console.log(JSON.stringify(layout, null, 2)); continue }
      results.push({ file: it.path, screen: layout.screen, width: layout.width, height: layout.height, defects: checkLayout(layout, { allowMissing: opts.allowMissing }) })
    } catch (e) { console.error(`ui-layout: could not look at ${it.path}: ${e.message}`); return 2 }
  }
  if (opts.emit) return 0
  const n = results.reduce((s, r) => s + r.defects.length, 0)
  if (opts.json) console.log(JSON.stringify({ defects: n, results }, null, 2))
  else {
    for (const r of results) {
      if (!r.defects.length) console.log(`${r.file}: ${r.screen} ${r.width}x${r.height} passed`)
      for (const d of r.defects) console.log(`${r.file} ${d.rule} ${d.id} ${d.message}`)
    }
    console.log(`ui-layout: ${n} defects in ${results.length} layouts`)
  }
  return n ? 1 : 0
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) process.exit(main(process.argv.slice(2)))
