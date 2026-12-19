import test from 'node:test'
import assert from 'node:assert/strict'
import { availableImpacts, missingDependencies } from '../src/components/story-canvas/revision.ts'

const preview = {
  input: { relationId: 'r' },
  items: [
    { id: 'outline', requires: [] },
    { id: 'body', requires: ['outline'] },
    { id: 'turn', requires: ['outline'] },
  ],
  impacts: ['body', 'relation:r', 'event:x', 'evidence:y'].map((key) => ({ key })),
}
test('改稿和转折不能脱离新提纲采纳', () => {
  assert.deepEqual(missingDependencies(preview, ['body']), ['outline'])
  assert.deepEqual(missingDependencies(preview, ['turn']), ['outline'])
  assert.deepEqual(missingDependencies(preview, ['body', 'outline']), [])
})
test('未选关系仍需复核，正文改写才使原证据过期', () => {
  const keys = (ids) => availableImpacts(preview, ids).map((i) => i.key)
  assert.deepEqual(keys(['outline']), ['body', 'relation:r', 'event:x'])
  assert.deepEqual(keys(['outline', 'body']), ['relation:r', 'event:x', 'evidence:y'])
  assert.deepEqual(keys(['outline', 'body', 'turn']), ['event:x', 'evidence:y'])
})
