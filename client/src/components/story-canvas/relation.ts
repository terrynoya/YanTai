import type { Beat } from './projection'
export type Stage = {
  sceneId?: string
  sceneTitle?: string
  ord: number
  review?: boolean
  id: string
  chapterId: string
  idx: number
  value: string
  note: string
  evidence?: { id: string; chapterId: string; idx: number; title: string; missing?: boolean }
}
export type Edge = {
  id: string
  fromId: string
  toId: string
  before: string
  value: string
  change: 'same' | 'changed' | 'new'
  stages: Stage[]
}
export type Graph = { edges: Edge[]; tracks: { id: string; name: string }[]; compareChapterId: string }
export type Preview = {
  operation?: string
  chapterId?: string
  sceneRevision?: string
  parts?: import('./scenes').Part[]
  previewId: string
  requestId: string
  label: string
  before: string
  after: string
  note: string
  evidence: string
  impact: string
}
export type Edit = { edge?: Edge; stage?: Stage; event?: Beat; person?: string }
export type Chapter = { id: string; idx: number }
export function describe(e: Edge) {
  return e.change === 'changed'
    ? e.before + ' → ' + e.value
    : e.change === 'new'
      ? '新增 · ' + e.value
      : '仍为' + e.value
}
export function neighborhood(edges: Edge[], root: string, expand: boolean) {
  const ids = new Set([root])
  for (let i = 0; i < (expand ? 2 : 1); i++) {
    const previous = new Set(ids)
    for (const e of edges)
      if (previous.has(e.fromId) || previous.has(e.toId)) {
        ids.add(e.fromId)
        ids.add(e.toId)
      }
  }
  return edges.filter((e) => ids.has(e.fromId) && ids.has(e.toId))
}
export function position(id: string, root: string, slots: Map<string, number>) {
  if (id === root) return { x: 0, y: 0 }
  if (!slots.has(id)) slots.set(id, slots.size)
  const n = slots.get(id)!,
    row = Math.floor(n / 2)
  return { x: n % 2 === 0 ? 300 : -300, y: Math.ceil(row / 2) * (row % 2 ? 110 : -110) }
}
