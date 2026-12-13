// node --test .bench/ui-layout.test.mjs
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { fromUiautomator, checkLayout } from './ui-layout.mjs'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const BIN = path.join(HERE, 'ui-layout.mjs')
const FIX = path.join(HERE, 'fixtures/ui-layout')
const run = (...args) => {
  const r = spawnSync('node', [BIN, '--json', ...args.map(a => (a.startsWith('-') || a.startsWith('/') ? a : path.join(FIX, a)))], { encoding: 'utf8' })
  const out = r.stdout ? JSON.parse(r.stdout) : null
  return { code: r.status, defects: out ? out.results.flatMap(x => x.defects.map(d => `${d.rule}:${d.id}`)) : [], raw: r }
}

test('a layout inside the first screen and clear of the composer passes', () => {
  const r = run('home-pass.json')
  assert.equal(r.code, 0); assert.deepEqual(r.defects, [])
})
test('home.needs is only required when present', () => {
  assert.equal(run('home-no-needs.json').code, 0)
})
test('an essential below the fold fails R9', () => {
  const r = run('home-below-fold.json')
  assert.equal(r.code, 1); assert.ok(r.defects.includes('R9:home.apps'))
})
test('an essential covered by the composer fails R9', () => {
  const r = run('home-covered.json')
  assert.equal(r.code, 1); assert.deepEqual(r.defects, ['R9:home.automations'])
})
test('a missing required element fails R9, and --allow-missing waives it', () => {
  assert.deepEqual(run('home-missing-search.json').defects, ['R9:home.search'])
  const r = spawnSync('node', [BIN, '--allow-missing', 'home.search', path.join(FIX, 'home-missing-search.json')], { encoding: 'utf8' })
  assert.equal(r.status, 0)
})
test('an element off the right edge fails R9 on the Mac size', () => {
  assert.deepEqual(run('system-off-right.json').defects, ['R9:system.menu'])
  assert.equal(run('system-mac-pass.json').code, 0)
})
test('clipped text and a wrapped button label fail R10', () => {
  assert.deepEqual(run('home-clipped.json').defects.sort(), ['R10:home.title', 'R10:system.primary'])
})
test('uiautomator XML converts: tags from resource-id, pixels, size from the root', () => {
  const xml = fs.readFileSync(path.join(FIX, 'home-uiautomator.xml'), 'utf8')
  const l = fromUiautomator(xml)
  assert.equal(l.screen, 'home'); assert.equal(l.width, 1080); assert.equal(l.height, 2400)
  assert.equal(l.elements.length, 7)
  assert.deepEqual(l.elements.find(e => e.id === 'home.needs'), { id: 'home.needs', x: 48, y: 460, w: 984, h: 440, text: 'Needs you' })
  assert.deepEqual(checkLayout(l), [])
})
test('--android checks a dump, and fails when an element is off screen', () => {
  assert.equal(run('--android', path.join(FIX, 'home-uiautomator.xml')).code, 0)
  const r = run('--android', path.join(FIX, 'home-uiautomator-bad.xml'))
  assert.equal(r.code, 1); assert.ok(r.defects.includes('R9:home.apps'))
})
test('a folder contributes its layouts and dumps', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'ui-layout-'))
  fs.copyFileSync(path.join(FIX, 'home-pass.json'), path.join(dir, 'a.json'))
  fs.copyFileSync(path.join(FIX, 'home-uiautomator.xml'), path.join(dir, 'b.xml'))
  assert.equal(run(dir).code, 0)
  fs.copyFileSync(path.join(FIX, 'home-covered.json'), path.join(dir, 'c.json'))
  assert.equal(run(dir).code, 1)
  fs.rmSync(dir, { recursive: true })
})
test('exit 2 when it cannot look: no files, unreadable file, bad JSON, not a dump', () => {
  assert.equal(spawnSync('node', [BIN], { encoding: 'utf8' }).status, 2)
  assert.equal(spawnSync('node', [BIN, '/nonexistent.json'], { encoding: 'utf8' }).status, 2)
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'ui-layout-'))
  fs.writeFileSync(path.join(dir, 'x.json'), '{nope')
  assert.equal(spawnSync('node', [BIN, path.join(dir, 'x.json')], { encoding: 'utf8' }).status, 2)
  fs.writeFileSync(path.join(dir, 'y.xml'), '<foo/>')
  assert.equal(spawnSync('node', [BIN, path.join(dir, 'y.xml')], { encoding: 'utf8' }).status, 2)
  fs.rmSync(dir, { recursive: true })
})

test('a primary that is part of the composer is not covered by it, but must lie inside it', () => {
  const base = { screen: 'system', width: 1280, height: 800, elements: [
    { id: 'system.back', x: 10, y: 10, w: 20, h: 20 }, { id: 'system.menu', x: 1200, y: 10, w: 20, h: 20 },
    { id: 'system.state', x: 100, y: 80, w: 300, h: 20 }, { id: 'system.health', x: 100, y: 500, w: 600, h: 200 },
    { id: 'system.composer', x: 100, y: 200, w: 1000, h: 140 } ] }
  const inside = { ...base, elements: [...base.elements, { id: 'system.primary', x: 1000, y: 290, w: 80, h: 32, part_of: 'system.composer' }] }
  assert.deepEqual(checkLayout(inside).filter(d => d.id === 'system.primary'), [])
  const undeclared = { ...base, elements: [...base.elements, { id: 'system.primary', x: 1000, y: 290, w: 80, h: 32 }] }
  assert.ok(checkLayout(undeclared).some(d => d.id === 'system.primary' && /covered/.test(d.message)))
  const outside = { ...base, elements: [...base.elements, { id: 'system.primary', x: 1000, y: 380, w: 80, h: 32, part_of: 'system.composer' }] }
  assert.ok(checkLayout(outside).some(d => d.id === 'system.primary' && /outside/.test(d.message)))
})
