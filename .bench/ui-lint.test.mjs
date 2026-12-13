// node --test .bench/ui-lint.test.mjs
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const LINT = path.join(HERE, 'ui-lint.mjs')
const FIX = path.join(HERE, 'fixtures/ui-lint')

function run(file, ...flags) {
  const r = spawnSync('node', [LINT, '--json', ...flags, path.join(FIX, file)], { encoding: 'utf8' })
  const out = r.stdout ? JSON.parse(r.stdout) : null
  return { code: r.status, out, findings: out ? out.findings.map(f => `${f.line}:${f.rule}:${f.term}`) : [] }
}
const has = (r, ...keys) => { for (const k of keys) assert.ok(r.findings.includes(k), `missing ${k}; got ${r.findings.join(' ')}`) }

test('Swift: R1 terms fire on Text, Button, Label, Section, assignments and labelled args', () => {
  const r = run('bad.swift')
  assert.equal(r.code, 1)
  has(r, '5:R1:System', '6:R1:Operator', '7:R1:Draft', '8:R1:Promise', '9:R1:broken', '13:R1:Lab',
    '17:R1:at risk', '18:R1:Inbox', '19:R1:observed', '20:R1:Resource')
  assert.ok(r.findings.includes('9:R1:Part'), 'parts as a noun')
})

test('Swift: R2 raw fields and raw counts fire', () => {
  const r = run('bad.swift')
  has(r, '10:R2:summary', '11:R2:path', '11:R2:manifest', '12:R2:raw-count', '19:R2:key')
})

test('Swift: R11 raw colour and font size are errors, raw spacing is a warning', () => {
  const r = run('bad.swift')
  has(r, '14:R11:color-rgb', '15:R11:font-size', '16:R11:color-hex-int', '21:R11:hex-color', '4:R11:spacing', '17:R11:padding')
  const sev = Object.fromEntries(r.out.findings.map(f => [`${f.line}:${f.term}`, f.severity]))
  assert.equal(sev['4:spacing'], 'warning')
  assert.equal(sev['17:padding'], 'warning')
  assert.equal(sev['15:font-size'], 'error')
})

test('Swift: no false positives (SystemImage, icon names, routes, identifiers, comments, tokens)', () => {
  const r = run('good.swift')
  assert.deepEqual(r.findings, [])
  assert.equal(r.code, 0)
})

test('Swift: allow comments, on the line or alone on the line above', () => {
  const r = run('allow.swift')
  assert.ok(!r.findings.includes('4:R1:Inbox'), 'allow by term')
  assert.ok(!r.findings.includes('5:R1:Promise'), 'allow by rule')
  assert.ok(!r.findings.includes('7:R1:System'), 'allow on the line above')
  assert.ok(!r.findings.includes('9:R2:summary'), 'allow an R2 id')
  assert.ok(!r.findings.includes('10:R11:font-size'), 'allow an R11 id')
})

test('Swift: an allow without a reason, or for another term, does not hide the finding', () => {
  const r = run('allow.swift')
  has(r, '8:allow:Draft', '8:R1:Draft', '11:R1:Manifest')
  assert.equal(r.code, 1)
})

test('Kotlin: R1 terms fire on Text, named args, composables and assignments', () => {
  const r = run('bad.kt')
  assert.equal(r.code, 1)
  has(r, '4:R1:System', '5:R1:Operator', '6:R1:Draft', '7:R1:at risk', '11:R1:Lab', '12:R1:observed',
    '12:R1:kept', '12:R1:broken', '13:R1:Inbox', '14:R1:Resource', '15:R1:Unit', '16:R1:Part',
    '17:R1:Manifest', '21:R1:Promise')
})

test('Kotlin: R2 raw fields, templates and raw counts fire', () => {
  const r = run('bad.kt')
  has(r, '8:R2:summary', '9:R2:path', '9:R2:key', '10:R2:raw-count', '15:R2:facts')
})

test('Kotlin: R11 raw colour and sp are errors, raw dp is a warning', () => {
  const r = run('bad.kt')
  has(r, '4:R11:font-size', '6:R11:color-hex-int', '18:R11:color-parse', '19:R11:hex-color', '7:R11:raw-dp')
  assert.equal(r.out.findings.find(f => f.term === 'raw-dp').severity, 'warning')
  assert.ok(!r.findings.includes('4:R11:raw-sp'), 'fontSize = N.sp reports once')
})

test('Kotlin: no false positives (testTag, ids, routes, a char literal quote, comments, tokens)', () => {
  const r = run('good.kt')
  assert.deepEqual(r.findings, [])
  assert.equal(r.code, 0)
})

test('Kotlin: allow comments and their limits', () => {
  const r = run('allow.kt')
  for (const k of ['3:R1:Inbox', '4:R1:Promise', '6:R1:System', '7:R2:summary', '8:R11:font-size'])
    assert.ok(!r.findings.includes(k), `${k} should be allowed`)
  has(r, '9:allow:Draft', '9:R1:Draft', '10:R1:Manifest')
})

test('warnings alone exit 0, and 1 with --strict', () => {
  const r = run('warn.kt')
  assert.equal(r.code, 0)
  assert.equal(r.out.warnings, 1)
  assert.equal(run('warn.kt', '--strict').code, 1)
})

test('cased-word: System, Lab and Unit capitalised anywhere in a literal; lowercase stays allowed', () => {
  const sw = run('bad.swift')
  has(sw, '27:R1:System', '28:R1:System', '29:R1:Lab', '30:R1:Unit')
  const kt = run('bad.kt')
  has(kt, '24:R1:System', '25:R1:System', '26:R1:Lab', '27:R1:Unit')
  assert.deepEqual(run('good.swift').findings, [])
  assert.deepEqual(run('good.kt').findings, [])
})

test('R13 Kotlin: a second token system, text-coloured button fills, non-capsule buttons', () => {
  const r = run('r13-bad.kt')
  has(r, '2:R13:token-object', '2:R13:token-lab-use', '5:R13:token-object', '6:R13:token-lab-object', '7:R13:token-locals',
    '8:R13:token-top-level', '11:R13:button-fill-text', '15:R13:token-lab-use', '16:R13:button-container-text',
    '17:R13:button-fill-text', '21:R13:button-shape', '25:R13:button-shape')
})

test('R13 Swift: a second token system, text-coloured button fills, non-capsule buttons', () => {
  const r = run('r13-bad.swift')
  has(r, '2:R13:token-object', '2:R13:token-color-set', '5:R13:token-object', '8:R13:token-color-set', '11:R13:token-lab-use',
    '12:R13:token-lab-use', '15:R13:button-fill-text', '20:R13:button-shape', '25:R13:button-fill-text')
})

test('R13: capsules, accent fills, text fill on a card and theme radii pass', () => {
  for (const f of ['r13-good.kt', 'r13-good.swift']) {
    const r = run(f)
    assert.deepEqual(r.findings.filter(x => x.includes(':R13:')), [], f)
  }
})

test('R13: an allow comment keeps one finding', () => {
  const r = spawnSync('node', [LINT, '--json', path.join(FIX, 'r13-allow.kt')], { encoding: 'utf8' })
  assert.deepEqual(JSON.parse(r.stdout).findings.filter(f => f.rule === 'R13'), [])
})

test('R9 sheet-status-bar: a ModalBottomSheet needs statusBarsPadding or status-bar insets', () => {
  const bad = run('sheet-bad.kt')
  has(bad, '4:R9:sheet-status-bar', '5:R9:sheet-status-bar')
  assert.deepEqual(run('sheet-good.kt').findings, [])
  assert.deepEqual(run('sheet-allow.kt').findings.filter(f => f.includes(':R9:')), [])
})

test('R15: weights and sizes that are not theme tokens fire; tokens and plain words pass', () => {
  const sw = run('r15-bad.swift')
  has(sw, '4:R15:type-weight', '5:R15:type-weight', '6:R15:type-weight', '6:R15:type-size', '7:R15:type-size', '8:R15:type-weight', '9:R15:type-size')
  const kt = run('r15-bad.kt')
  has(kt, '3:R15:type-weight', '4:R15:type-weight', '5:R15:type-weight', '5:R15:type-size', '6:R15:type-size',
    '7:R15:type-weight', '8:R15:type-weight', '9:R15:type-weight')
  for (const f of ['r15-good.swift', 'r15-good.kt']) assert.deepEqual(run(f).findings.filter(x => x.includes(':R15:')), [], f)
})

test('exit 2 when it cannot run', () => {
  const a = spawnSync('node', [LINT, '--config', '/nonexistent.json'], { encoding: 'utf8' })
  assert.equal(a.status, 2)
  const b = spawnSync('node', [LINT, path.join(FIX, 'nothing.txt')], { encoding: 'utf8' })
  assert.equal(b.status, 2)
})

test('the plain output has file:line RULE term message', () => {
  const r = spawnSync('node', [LINT, path.join(FIX, 'bad.kt')], { encoding: 'utf8' })
  assert.match(r.stdout, /bad\.kt:4 R1 System /)
})

test('the configured scope matches the Lab screens and skips theme files', () => {
  const r = spawnSync('node', [LINT, '--json'], { encoding: 'utf8' })
  assert.ok([0, 1].includes(r.status), r.stderr)
  const files = new Set(JSON.parse(r.stdout).findings.map(f => f.file))
  for (const f of files) assert.doesNotMatch(f, /\/theme\/|\/Theme\//)
})
