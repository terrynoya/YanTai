import test from 'node:test'
import assert from 'node:assert/strict'
import { describe, position, neighborhood } from '../src/components/story-canvas/relation.ts'

test('关系线保留方向和同一对人物的多重关系，第二层按需展开', () => {
  const edges = [
    ['x', 'y'],
    ['y', 'x'],
    ['x', 'y'],
    ['z', 'y'],
    ['z', 'w'],
  ].map(([fromId, toId], id) => ({ id, fromId, toId }))
  assert.deepEqual(neighborhood(edges, 'x', false), edges.slice(0, 3))
  assert.deepEqual(neighborhood(edges, 'x', true), edges.slice(0, 4))
  assert.equal(describe({ change: 'changed', before: '信任', value: '怀疑' }), '信任 → 怀疑')
  assert.equal(describe({ change: 'new', value: '好友' }), '新增 · 好友')
})
test('切章、过滤和新增邻居不会重新排列已有角色', () => {
  const slots = new Map()
  const get = (id) => position(id, 'x', slots)
  const initial = ['x', 'y', 'z'].map(get)
  const next = ['z', 'a', 'b', 'y', 'x'].map(get)
  assert.deepEqual([next[4], next[3], next[0]], initial)
  assert.equal(new Set(next.map((v) => JSON.stringify(v))).size, 5)
})
