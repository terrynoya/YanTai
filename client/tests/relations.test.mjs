import { test } from 'node:test'
import assert from 'node:assert/strict'
import { projectCast } from '../src/components/cast/relations.ts'

const people = [{ id: 'a' }, { id: 'b' }, { id: 'c' }, { id: 'x', status: 'ignored' }]
const stage = (idx, value) => ({ id: 's' + idx, chapterId: 'c' + idx, fromChapter: idx, value })
const link = {
  id: 'ab',
  fromId: 'a',
  toId: 'b',
  kind: '',
  stages: [stage(2, '好友'), stage(9, '和解'), stage(6, '反目')],
}
const apps = [
  { characterId: 'a', chapterId: 'c6', idx: 6, count: 2 },
  { characterId: 'c', chapterId: 'c8', idx: 8, count: 1 },
]
function view(scope, idx, links = [link]) {
  return projectCast(people, links, apps, scope, { id: 'c' + idx, idx })
}

test('chapter-end relationships include backfills and never list future stages', () => {
  for (const [idx, kind] of [
    [1, undefined],
    [2, '好友'],
    [5, '好友'],
    [6, '反目'],
    [7, '反目'],
    [9, '和解'],
  ]) {
    const r = view('through', idx).relations[0]
    assert.equal(r?.kind, kind)
    assert.ok(!r || r.history.every((s) => s.fromChapter <= idx))
  }
  assert.deepEqual(
    view('through', 5).people.map((c) => c.id),
    ['a', 'b'],
  )
  assert.equal(view('all', 1).relations[0].kind, '和解')
  assert.deepEqual(
    view('all', 1).people.map((c) => c.id),
    ['a', 'b', 'c'],
  )
})
test('chapter appearance filter separates on-stage characters from changes involving absent characters', () => {
  const chapter = view('here', 6)
  assert.deepEqual(
    chapter.people.map((p) => p.id),
    ['a'],
  )
  assert.equal(chapter.relations[0].offstage, true)
  assert.equal(chapter.relations[0].changed, true)
  assert.deepEqual(view('here', 8).relations, [])
  const both = projectCast(
    people,
    [link],
    [...apps, { characterId: 'b', chapterId: 'c6', idx: 6, count: 1 }],
    'here',
    { id: 'c6', idx: 6 },
  )
  assert.equal(both.relations[0].offstage, false)
})
test('legacy static relation survives, ignored and self edges are excluded', () => {
  const links = [
    { ...link, kind: '同事' },
    { ...link, toId: 'x' },
    { ...link, toId: 'a' },
  ]
  assert.deepEqual(
    view('through', 1, links).relations.map((r) => r.kind),
    ['同事'],
  )
  assert.equal(view('all', 9, links).relations.length, 1)
  assert.equal(view('through', 2, links).relations[0].history[0].value, '同事')
})
