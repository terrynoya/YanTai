import test from 'node:test'
import assert from 'node:assert/strict'
import { storyColumns, tickLabel, plan } from '../src/components/timeline/story.ts'

function event(id, start, end, clock = 'day') {
  return { id, source: id === 'D' ? 'planned' : 'manual', timing: { clock, start, end, rank: 0 } }
}

test('A–D 倒叙、隐藏计划、基准失效均不改变章序', () => {
  const rows = [event('A',4800,4801), event('B',5520,5521), event('C',480,481), event('D',5760,7200)]
  const ids = items => storyColumns(items).flatMap(col => col.events.map(e => e.id))
  assert.deepEqual(ids(rows), ['C','A','B','D'])
  assert.deepEqual(ids(rows.filter(e => !plan(e))), ['C','A','B'])
  assert.deepEqual(rows.map(e => e.id), ['A','B','C','D'])
  assert.equal(tickLabel('day',480), '第1天 08:00')
  rows[0] = event('A',null,null)
  rows[2] = event('C',null,null)
  const last = storyColumns(rows).at(-1)
  assert.equal(last.key,'pending')
  assert.deepEqual(last.events.map(e => e.id),['A','C'])
})

test('重叠时间合并、右端点相接分开、不同纪年互不比较', () => {
  const cols = storyColumns([event('A',0,120), event('B',60,90), event('C',120,121), event('D',0,60,'苍澜历')])
  assert.deepEqual(cols.map(c => c.events.length), [2,1,1])
  assert.equal(cols[2].title,'苍澜历 · 0')
})
