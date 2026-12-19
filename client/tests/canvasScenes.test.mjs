import test from 'node:test'
import assert from 'node:assert/strict'
import {
  mergePair,
  moveScene,
  sceneState,
  rangeFromSelection,
} from '../src/components/story-canvas/scenes.ts'

test('UTF-16 框选转换成码点，合并保留原边界和两条摘要', () => {
  const text = '📜验信。取证'
  assert.deepEqual(rangeFromSelection(text, 2, 5), { start: 1, end: 4 })
  const parts = [
    { start: 0, end: 4, summary: '验信' },
    { start: 4, end: 6, summary: '取证' },
  ]
  assert.deepEqual(mergePair(parts, 0), [{ start: 0, end: 6, summary: '验信；取证' }])
  assert.equal(parts.length, 2)
})
test('编排仅产生预览，手柄与菜单不能移动锁定场', () => {
  const rows = [{ id: 'a' }, { id: 'b', status: 'locked' }, { id: 'c' }, { id: 'd' }]
  assert.throws(() => moveScene(rows, 0, 3), /锁定/)
  assert.deepEqual(moveScene(rows, 3, 2), ['a', 'b', 'd', 'c'])
  assert.deepEqual(
    rows.map((r) => r.id),
    ['a', 'b', 'c', 'd'],
  )
})
test('排除本场后才是场前，章末记录不会提前生效', () => {
  const edge = {
    stages: [
      { chapterId: 'a', value: '信任' },
      { chapterId: 'b', sceneId: 's', ord: 0, value: '怀疑' },
      { chapterId: 'b', sceneId: 't', ord: 1, value: '决裂' },
      { chapterId: 'b', value: '和解' },
    ],
  }
  assert.equal(sceneState(edge, 'b', { ord: 0 }, false), '信任')
  assert.equal(sceneState(edge, 'b', { ord: 1 }, false), '怀疑')
  assert.equal(sceneState(edge, 'b', { ord: 1 }, true), '决裂')
})
