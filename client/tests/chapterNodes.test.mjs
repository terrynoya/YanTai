import { test } from 'node:test'
import assert from 'node:assert/strict'
import { chapterNodes, editorOffset, bodyOffset } from '../src/components/timeline/chapterNodes.ts'

function event(id, start, quote, source = 'manual') {
  return {
    id,
    chapterId: 'c',
    source,
    evidenceState: 'bound',
    story: {
      evidence: quote ? { start, quote } : undefined,
    },
  }
}
const rows = (result) => result.sections.flatMap((s) => s.rows)

test('body order, deduplication, chapter and source boundaries', () => {
  const a = event('A', 0, '雨🌧')
  const b = event('B', 4, '天')
  const result = chapterNodes(
    'c',
    '雨🌧\r\n天晴',
    [
      b,
      a,
      a,
      event('summary', 0, '雨', 'confirm'),
      event('outline', 0, '雨', 'plan'),
      event('P', undefined, undefined, 'planned'),
      event('old', 4, '风'),
      { ...a, id: 'other', chapterId: 'd' },
    ],
    [],
    false,
  )
  assert.equal(result.length, 6)
  assert.deepEqual(
    rows(result).map((r) => r.key),
    ['A', 'B', 'old', 'P'],
  )
  assert.deepEqual([result.bound, result.stale, result.loose, result.plans], [2, 1, 1, 1])
  assert.equal(editorOffset('雨🌧\r\n天晴', 4), 3)
  assert.equal(bodyOffset('雨🌧\r\n天晴', 3), 4)
})
test('scene gaps, cross-boundary quotes, unverified and overlapping ranges', () => {
  const scene = (id, bodyStart, bodyEnd, verifiedText) => ({
    id,
    title: id,
    chapterId: 'c',
    ord: bodyStart,
    bodyStart,
    bodyEnd,
    verifiedText,
  })
  const a = scene('A', 0, 2, '甲乙')
  const b = scene('B', 3, 5, '丁戊')
  const make = (scenes, dirty = false) =>
    chapterNodes('c', '甲乙丙丁戊', [event('e', 1, '乙丙丁'), event('f', 2, '丙')], scenes, dirty)
  assert.deepEqual(
    make([b, a]).sections.map((s) => s.title),
    ['场景 · A', '正文', '场景 · B'],
  )
  assert.equal(rows(make([a, b]))[0].cross, true)
  for (const scenes of [
    [a, scene('B', 1, 3, '乙丙')],
    [{ ...a, verifiedText: '错' }],
    [{ ...a, bodyEnd: 9 }],
  ])
    assert.equal(make(scenes).sections[0].title, '正文')
  assert.equal(make([a, b], true).stale, 2)
})
test('long handwritten text is navigable without inventing events or dates', () => {
  const result = chapterNodes('c', '# 开头\n' + '🌧好。\n'.repeat(2500), [], [], false)
  assert.equal(result.bound, 0)
  assert.equal(result.sections[0].title, '开头')
  assert.ok(rows(result).length >= 10 && rows(result).length < 20)
  assert.ok(rows(result).every((r) => !r.event && r.start >= 0))
  assert.deepEqual(rows(chapterNodes('c', '', [], [], false)), [])
})
test('repeated quote stays at the saved position and stale evidence never jumps', () => {
  const e = event('q', 3, '你好')
  const make = (e) => rows(chapterNodes('c', '你好\n你好', [e], [], false)).find((r) => r.event)
  assert.equal(make(e).start, 3)
  assert.equal(make({ ...e, evidenceState: 'stale' }).start, undefined)
})
