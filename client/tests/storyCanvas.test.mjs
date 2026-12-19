import test from 'node:test'
import assert from 'node:assert/strict'
import {
  projectChapter,
  joins,
  timeSort,
  evidenceMatches,
} from '../src/components/story-canvas/projection.ts'

const event = (id, actorIds, mentionIds = [], source = 'manual') => ({
  chapterId: 'a',
  id,
  actorIds,
  mentionIds,
  source,
})
const chapter = { id: 'a' }
const actors = [{ id: 'x' }, { id: 'z' }, { id: 'y' }]
const d = {
  events: [event('e', ['x', 'y'], ['z']), event('p', ['x', 'z'], [], 'planned')],
  turns: [],
  appearances: [{ characterId: 'z', chapterId: 'a', count: 2 }],
}
test('共同参与只统计实际事件，空心提及和同章索引不构成交汇', () => {
  assert.deepEqual(
    projectChapter(d, chapter, ['x', 'y']).shared.map((e) => e.id),
    ['e'],
  )
  const group = projectChapter(d, chapter, ['x', 'z'])
  assert.equal(group.apart, true)
  assert.equal(group.shared.length, 0)
  assert.deepEqual(
    joins(d.events, actors).map((j) => [j.top, j.bottom, j.lane]),
    [
      [0, 2, 0],
      [0, 1, 1],
    ],
  )
})
test('无人物事件有独立轨道，发生顺序分时钟，未知时间排末尾', () => {
  assert.equal(
    projectChapter({ ...d, events: [event('solo', [])] }, chapter, []).byPerson.get('')[0].id,
    'solo',
  )
  const sample = [null, 8, 4].map((start) => ({ timing: { clock: 'day', start } }))
  assert.deepEqual(
    sample.sort(timeSort).map((e) => e.timing.start),
    [4, 8, null],
  )
})
test('原文只在核验过的码点位置匹配，重复句不另找位置', () => {
  const x = { state: 'bound', start: 1, end: 3, quote: '取信' }
  assert.ok(evidenceMatches('📜取信取信', x))
  assert.ok(!evidenceMatches('📜换信取信', x))
  assert.ok(!evidenceMatches('📜取信', { ...x, state: 'stale' }))
})
