#!/usr/bin/env node
// ui-lint: scans the Lab screens (Swift and Kotlin) for R1 banned words, R2 raw API fields
// and R11 raw values. See docs/UI-RULES.md. No dependencies.
//
//   node .bench/ui-lint.mjs [--json] [--strict] [--root DIR] [--config FILE] [FILE...]
//
// Output, one finding per line:  file:line RULE term message
// Exit: 0 clean, 1 findings, 2 could not run. Warnings (raw spacing) print but do not fail
// unless --strict. A line carries `// ui-lint: allow <term> <why>` to keep a flagged literal;
// the comment may also sit alone on the line above. <term> is the term, the rule (R1) or *.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const CTRL = '\u0001' // stands for a masked character inside a string literal

// ---------- masking: blank comments, hide string contents, collect literals ----------

function skipString(src, i, lang) {
  // src[i] is the opening quote; returns the index after the closing quote.
  const triple = src.startsWith('"""', i)
  let j = i + (triple ? 3 : 1)
  while (j < src.length) {
    const c = src[j]
    if (c === '\\') {
      if (lang === 'swift' && src[j + 1] === '(') { j = balanced(src, j + 2, '(', ')', lang); continue }
      j += 2; continue
    }
    if (lang === 'kotlin' && c === '$' && src[j + 1] === '{') { j = balanced(src, j + 2, '{', '}', lang); continue }
    if (triple) { if (src.startsWith('"""', j)) return j + 3 }
    else {
      if (c === '"') return j + 1
      if (c === '\n') return j // unterminated: stop, stay robust
    }
    j++
  }
  return j
}

function balanced(src, i, open, close, lang) {
  // i is just after an opening bracket; returns the index after its match.
  let depth = 1
  while (i < src.length) {
    const c = src[i]
    if (c === '"') { i = skipString(src, i, lang); continue }
    if (c === open) depth++
    else if (c === close && --depth === 0) return i + 1
    i++
  }
  return i
}

export function mask(src, lang) {
  const out = src.split('')
  const strings = []
  let i = 0
  const blank = (a, b) => { for (let k = a; k < b; k++) if (out[k] !== '\n') out[k] = ' ' }
  while (i < src.length) {
    const c = src[i]
    if (c === '/' && src[i + 1] === '/') { let j = src.indexOf('\n', i); if (j < 0) j = src.length; blank(i, j); i = j; continue }
    if (c === '/' && src[i + 1] === '*') { let j = src.indexOf('*/', i + 2); j = j < 0 ? src.length : j + 2; blank(i, j); i = j; continue }
    if (c === '"') {
      const triple = src.startsWith('"""', i)
      const end = skipString(src, i, lang)
      const q = triple ? 3 : 1
      const cs = i + q
      const ce = Math.max(cs, end - (src[end - 1] === '"' && end - i >= 2 * q ? q : 0))
      strings.push({ start: i, end, cs, ce })
      for (let k = cs; k < ce; k++) if (out[k] !== '\n') out[k] = CTRL
      i = end; continue
    }
    if (lang === 'kotlin' && c === "'") {
      const m = /^'(\\u[0-9a-fA-F]{4}|\\.|[^'\\])'/.exec(src.slice(i, i + 8))
      if (m) { for (let k = i + 1; k < i + m[0].length - 1; k++) out[k] = CTRL; i += m[0].length; continue }
    }
    i++
  }
  return { masked: out.join(''), strings }
}

// The static text of a literal with each interpolation replaced by a space, and the
// interpolated expressions.
export function literalParts(src, s, lang) {
  let text = ''
  const exprs = []
  let i = s.cs
  while (i < s.ce) {
    const c = src[i]
    if (c === '\\') {
      if (lang === 'swift' && src[i + 1] === '(') {
        const e = balanced(src, i + 2, '(', ')', lang)
        exprs.push(src.slice(i + 2, e - 1)); text += ' '; i = e; continue
      }
      const n = src[i + 1]
      text += n === 'n' || n === 't' ? ' ' : n
      i += 2; continue
    }
    if (lang === 'kotlin' && c === '$') {
      if (src[i + 1] === '{') {
        const e = balanced(src, i + 2, '{', '}', lang)
        exprs.push(src.slice(i + 2, e - 1)); text += ' '; i = e; continue
      }
      const m = /^[A-Za-z_]\w*/.exec(src.slice(i + 1, s.ce))
      if (m) { exprs.push(m[0]); text += ' '; i += 1 + m[0].length; continue }
    }
    text += c; i++
  }
  return { text, exprs }
}

// ---------- config, terms, globs ----------

function globToRegex(glob) {
  let re = ''
  for (let i = 0; i < glob.length; i++) {
    const c = glob[i]
    if (c === '*') {
      if (glob[i + 1] === '*') { i++; if (glob[i + 1] === '/') { i++; re += '(?:.*/)?' } else re += '.*' }
      else re += '[^/]*'
    } else if (c === '?') re += '[^/]'
    else if (c === '{') re += '(?:'
    else if (c === '}') re += ')'
    else if (c === ',') re += glob.slice(0, i).lastIndexOf('{') > glob.slice(0, i).lastIndexOf('}') ? '|' : ','
    else re += c.replace(/[.+^$()|[\]\\]/g, '\\$&')
  }
  return new RegExp('^' + re + '$')
}

function staticPrefix(glob) {
  const parts = glob.split('/'); const keep = []
  for (const p of parts.slice(0, -1)) { if (/[*?{]/.test(p)) break; keep.push(p) }
  return keep.join('/') || '.'
}

function walk(dir, out) {
  let ents
  try { ents = fs.readdirSync(dir, { withFileTypes: true }) } catch { return }
  for (const e of ents) {
    if (e.name === '.git' || e.name === 'node_modules' || e.name === '.gradle') continue
    const p = path.join(dir, e.name)
    if (e.isDirectory()) walk(p, out); else out.push(p)
  }
}

function findFiles(root, config, key = 'scan') {
  const exclude = (config.exclude || []).map(globToRegex)
  const found = new Map()
  for (const lang of ['kotlin', 'swift']) {
    for (const glob of (config[key]?.[lang] || [])) {
      const re = globToRegex(glob)
      const files = []
      walk(path.join(root, staticPrefix(glob)), files)
      for (const f of files) {
        const rel = path.relative(root, f).split(path.sep).join('/')
        if (re.test(rel) && !exclude.some(x => x.test(rel))) found.set(rel, lang)
      }
    }
  }
  return [...found].sort(([a], [b]) => (a < b ? -1 : 1))
}

const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

function compileTerms(terms) {
  const r1 = []
  for (const t of terms.r1) {
    for (const form of t.forms) {
      const f = esc(form).replace(/\s+/g, '\\s+')
      r1.push({ term: t.term, kind: t.kind, form, instead: t.instead,
        re: t.kind === 'word' || t.kind === 'cased-word' ? new RegExp(`(?<![\\p{L}\\p{N}_])${f}(?![\\p{L}\\p{N}_])`, t.kind === 'word' ? 'iu' : 'u') : null })
    }
  }
  const comp = list => (list || []).map(p => ({ ...p, re: new RegExp(p.pattern, p.flags || '') }))
  const r2 = { swift: comp(terms.r2.swift), kotlin: comp(terms.r2.kotlin), text: comp(terms.r2.text) }
  const r11 = { swift: comp(terms.r11.swift), kotlin: comp(terms.r11.kotlin) }
  const r9 = (terms.r9?.[ 'kotlin' ] || []).map(p => ({ ...p, callRe: new RegExp(`(?<![\\w])${esc(p.call)}\\s*\\(`, 'g'), ok: p.satisfiedBy.map(x => new RegExp(x)) }))
  const r15 = { swift: comp(terms.r15?.swift), kotlin: comp(terms.r15?.kotlin) }
  const r13 = terms.r13 ? {
    suffix: new RegExp(`(?:${terms.r13.nameSuffixes.map(esc).join('|')})$`),
    window: { swift: new RegExp(terms.r13.windowPattern.swift), kotlin: new RegExp(terms.r13.windowPattern.kotlin) },
    swift: comp(terms.r13.swift), kotlin: comp(terms.r13.kotlin) } : null
  return { r1, r2, r11, r13, r9, r15 }
}

// ---------- scanning one file ----------

function lineIndex(src) {
  const starts = [0]
  for (let i = 0; i < src.length; i++) if (src[i] === '\n') starts.push(i + 1)
  return i => { let lo = 0, hi = starts.length - 1
    while (lo < hi) { const m = (lo + hi + 1) >> 1; if (starts[m] <= i) lo = m; else hi = m - 1 }
    return lo + 1 }
}

function argRanges(masked, open) {
  // open: index of '('. Returns the argument ranges and the index of the closing ')'.
  const args = []; let depth = 0; let s = open + 1; let i = open + 1
  for (; i < masked.length; i++) {
    const c = masked[i]
    if (c === '(' || c === '[' || c === '{') depth++
    else if (c === ')' || c === ']' || c === '}') {
      if (depth === 0) break
      depth--
    } else if (c === ',' && depth === 0) { args.push([s, i]); s = i + 1 }
  }
  if (masked.slice(s, i).trim()) args.push([s, i])
  return { args, close: i }
}

function valueEnd(masked, from) {
  let depth = 0; let i = from
  for (; i < masked.length; i++) {
    const c = masked[i]
    if (c === '(' || c === '[' || c === '{') depth++
    else if (c === ')' || c === ']' || c === '}') { if (depth === 0) break; depth-- }
    else if (depth === 0 && (c === ',' || c === '\n' || c === ';')) break
  }
  return i
}

export function scanSource(src, lang, rel, cfg, ct, defsOnly = false) {
  const { masked, strings } = mask(src, lang)
  const lineOf = lineIndex(src)
  const screen = cfg.screen[lang]
  const findings = []
  const seen = new Set()
  const add = (idx, rule, term, message, severity = 'error') => {
    const line = lineOf(idx)
    const k = `${line}|${rule}|${term}`
    if (seen.has(k)) return
    seen.add(k)
    findings.push({ file: rel, line, rule, term, message, severity })
  }

  // allow comments
  const lines = src.split('\n')
  const allows = new Map() // line -> [{term, why}]
  lines.forEach((text, n) => {
    const m = /ui-lint:\s*allow\s+(\S+)(?:\s+(.*?))?\s*(?:\*\/)?\s*$/.exec(text)
    if (!m) return
    const entry = { term: m[1].toLowerCase(), why: (m[2] || '').trim(), line: n + 1 }
    if (!entry.why) { findings.push({ file: rel, line: n + 1, rule: 'allow', term: m[1], message: 'allow comment needs a reason after the term', severity: 'error' }) }
    const target = /^\s*(\/\/|\/\*)/.test(text) ? n + 2 : n + 1
    for (const l of new Set([n + 1, target])) { if (!allows.has(l)) allows.set(l, []); allows.get(l).push(entry) }
  })

  const topStrings = strings
  const litsIn = (a, b) => topStrings.filter(s => s.start >= a && s.start < b)

  const checkLiteral = s => {
    const { text, exprs } = literalParts(src, s, lang)
    const t = text.trim()
    if (t) {
      const bare = t.replace(/[\s:.…!?]+$/, '').trim()
      for (const e of ct.r1) {
        if (e.kind === 'exact' ? bare.toLowerCase() === e.form.toLowerCase() : e.re.test(text)) {
          add(s.start, 'R1', e.term, `"${e.term}" is a Bench word on screen. Say: ${e.instead}`)
        }
      }
      for (const p of ct.r2.text) if (p.re.test(text)) add(s.start, 'R2', p.id, p.message)
    }
    return exprs
  }
  const checkCode = (idx, pieces) => {
    for (const piece of pieces) {
      const pc = piece.replace(/\s+/g, ' ')
      for (const p of ct.r2[lang]) if (p.re.test(pc)) add(idx, 'R2', p.id, p.message)
    }
  }
  const processValue = (a, b) => {
    const lits = litsIn(a, b)
    const pieces = [masked.slice(a, b).replace(new RegExp(CTRL, 'g'), '').replace(/["]/g, '')]
    for (const s of lits) pieces.push(...checkLiteral(s))
    checkCode(a + (masked.slice(a, b).length - masked.slice(a, b).trimStart().length), pieces)
  }
  const processArg = (a, b) => {
    const seg = masked.slice(a, b)
    let va = a
    const m = /^\s*([A-Za-z_]\w*)\s*(?::|=(?!=))\s*/.exec(seg)
    if (m) {
      if (screen.ignoreLabels.includes(m[1])) return
      va = a + m[0].length
    }
    if (masked.slice(va, b).trimStart().startsWith('{')) return
    processValue(va, b)
  }

  let m
  if (!defsOnly) {
  // A: known calls
  const callRe = new RegExp(`(?<![\\w])(?:${screen.calls.map(esc).join('|')})\\s*\\(`, 'g')
  while ((m = callRe.exec(masked))) {
    const open = m.index + m[0].length - 1
    const { args } = argRanges(masked, open)
    for (const [a, b] of args) processArg(a, b)
  }
  // B: labelled arguments and assignments that carry screen text, anywhere
  const labelRe = new RegExp(`\\b(?:${screen.labels.map(esc).join('|')})\\s*(?::|=(?!=))\\s*`, 'g')
  while ((m = labelRe.exec(masked))) {
    const a = m.index + m[0].length
    const b = valueEnd(masked, a)
    if (masked.slice(a, b).trimStart().startsWith('{')) continue
    processValue(a, b)
  }
  // C: a capitalised call whose first argument is a literal (a composable or view)
  const capRe = /(?<![\w.])([A-Z]\w*)\s*\(\s*(?=")/g
  const skip = new Set([...screen.skipCapitalCalls, ...screen.calls])
  while ((m = capRe.exec(masked))) {
    if (skip.has(m[1])) continue
    const a = m.index + m[0].length
    const s = topStrings.find(x => x.start === a)
    if (!s) continue
    const raw = src.slice(s.cs, s.ce)
    if (/^[a-z][\w.:/-]*$/.test(raw)) continue // an identifier or route, not words
    checkCode(a, checkLiteral(s))
  }

  // R11: raw values
  const nonScreen = new Set()
  for (const p of ct.r11[lang]) {
    if (p.where === 'string') {
      for (const s of topStrings) {
        const { text } = literalParts(src, s, lang)
        if (p.re.test(text.trim())) add(s.start, 'R11', p.id, p.message, p.severity)
      }
      continue
    }
    const re = new RegExp(p.re.source, p.re.flags.replace('g', '') + 'g')
    while ((m = re.exec(masked))) {
      const span = `${m.index}`
      const lineKey = `${lineOf(m.index)}|${p.severity}`
      // one error per raw size on a line: font-size already covers raw-sp
      if (p.id === 'raw-sp' && [...nonScreen].includes(lineKey + '|font-size')) continue
      if (p.id === 'font-size') nonScreen.add(lineKey + '|font-size')
      add(m.index, 'R11', p.id, p.message, p.severity)
      if (m[0].length === 0) re.lastIndex++
      void span
    }
  }

  }

  // R15: typography tokens (Lab scope only)
  if (!defsOnly) for (const p of ct.r15[lang]) {
    const re = new RegExp(p.re.source, p.re.flags.replace('g', '') + 'g')
    while ((m = re.exec(masked))) add(m.index, 'R15', p.id, p.message)
  }

  // R13: one token system, one look for controls
  if (ct.r13) {
    const decls = []
    const declRe = lang === 'kotlin' ? /\bfun\s+(?:<[^>]*>\s*)?(?:[\w.]+\.)?(\w+)/g : /\b(?:struct|class|enum|extension|func)\s+(\w+)/g
    while ((m = declRe.exec(masked))) {
      const eol = masked.indexOf('\n', m.index)
      decls.push({ idx: m.index, name: m[1], line: masked.slice(m.index, eol < 0 ? masked.length : eol), fn: m[0].startsWith('func') || m[0].startsWith('fun') })
    }
    const inButtonDecl = idx => {
      let kind = [true, false] // nearest func, nearest type
      let hit = false
      for (const want of kind) {
        let d = null
        for (const x of decls) { if (x.idx < idx && x.fn === want) d = x; else if (x.idx >= idx) break }
        if (d && (ct.r13.suffix.test(d.name) || /ButtonStyle/.test(d.line))) hit = true
      }
      return hit
    }
    for (const p of ct.r13[lang]) {
      if (defsOnly && p.scope !== 'all') continue
      const re = new RegExp(p.re.source, p.re.flags.replace('g', '') + 'g')
      while ((m = re.exec(masked))) {
        let ok = p.context === 'none'
        if (!ok) ok = inButtonDecl(m.index)
        if (!ok && p.context === 'name-or-window')
          ok = ct.r13.window[lang].test(masked.slice(Math.max(0, m.index - 300), m.index + 300))
        if (ok) add(m.index, 'R13', p.id, p.message)
        if (m[0].length === 0) re.lastIndex++
      }
    }
  }

  // R9: layout under the system bars (Kotlin sheets)
  if (lang === 'kotlin') for (const p of ct.r9 || []) {
    p.callRe.lastIndex = 0
    while ((m = p.callRe.exec(masked))) {
      const open = m.index + m[0].length - 1
      const { close } = argRanges(masked, open)
      const argText = masked.slice(open, close)
      if (!p.ok.some(re => re.test(argText))) add(m.index, 'R9', p.id, p.message)
    }
  }

  // apply allow comments
  const out = []
  for (const f of findings) {
    if (f.rule === 'allow') { out.push(f); continue }
    const list = allows.get(f.line) || []
    const ok = list.some(e => e.why && (e.term === '*' || e.term === f.term.toLowerCase() || e.term === f.rule.toLowerCase()))
    if (!ok) out.push(f)
  }
  return out.sort((x, y) => x.line - y.line)
}

// ---------- command line ----------

export function loadAll(root, configPath) {
  const config = JSON.parse(fs.readFileSync(configPath, 'utf8'))
  const termsPath = path.resolve(root, config.terms || '.bench/ui-terms.json')
  const ct = compileTerms(JSON.parse(fs.readFileSync(termsPath, 'utf8')))
  return { config, ct }
}

function main(argv) {
  const opts = { json: false, strict: false, root: path.resolve(HERE, '..'), config: null, files: [] }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a === '--json') opts.json = true
    else if (a === '--strict') opts.strict = true
    else if (a === '--root') opts.root = path.resolve(argv[++i])
    else if (a === '--config') opts.config = path.resolve(argv[++i])
    else if (a === '-h' || a === '--help') { console.log('usage: ui-lint.mjs [--json] [--strict] [--root DIR] [--config FILE] [FILE...]'); return 0 }
    else if (a.startsWith('--')) { console.error(`ui-lint: unknown option ${a}`); return 2 }
    else opts.files.push(a)
  }
  let loaded, files
  try {
    loaded = loadAll(opts.root, opts.config || path.join(opts.root, '.bench/ui-lint.json'))
    if (opts.files.length) {
      files = opts.files.map(f => {
        const ext = path.extname(f)
        const lang = ext === '.swift' ? 'swift' : ext === '.kt' ? 'kotlin' : null
        if (!lang) throw new Error(`not a Swift or Kotlin file: ${f}`)
        return [path.resolve(f), lang]
      })
    } else {
      files = findFiles(opts.root, loaded.config).map(([rel, lang]) => [path.join(opts.root, rel), lang, false])
      if (!files.length) throw new Error('the scope in ui-lint.json matched no files')
      const inScope = new Set(files.map(f => f[0]))
      for (const [rel, lang] of findFiles(opts.root, loaded.config, 'scanAll')) {
        const abs = path.join(opts.root, rel)
        if (!inScope.has(abs)) files.push([abs, lang, true])
      }
    }
  } catch (e) {
    console.error(`ui-lint: could not run: ${e.message}`)
    return 2
  }
  const findings = []
  try {
    for (const [abs, lang, defsOnly] of files) {
      const rel = path.relative(opts.root, abs).split(path.sep).join('/')
      findings.push(...scanSource(fs.readFileSync(abs, 'utf8'), lang, rel, loaded.config, loaded.ct, defsOnly))
    }
  } catch (e) {
    console.error(`ui-lint: could not run: ${e.stack || e.message}`)
    return 2
  }
  const errors = findings.filter(f => f.severity === 'error')
  const warnings = findings.filter(f => f.severity === 'warning')
  if (opts.json) {
    console.log(JSON.stringify({ files: files.length, errors: errors.length, warnings: warnings.length, findings }, null, 2))
  } else {
    for (const f of findings) console.log(`${f.file}:${f.line} ${f.rule} ${f.term} ${f.severity === 'warning' ? '(warning) ' : ''}${f.message}`)
    console.log(`ui-lint: ${errors.length} errors, ${warnings.length} warnings in ${files.length} files`)
  }
  return errors.length || (opts.strict && warnings.length) ? 1 : 0
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) process.exit(main(process.argv.slice(2)))
