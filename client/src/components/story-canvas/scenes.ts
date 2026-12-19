import type { Edge } from './relation'
export type Span = { start: number; end: number }
export type Part = Span & { title: string; summary: string; tension: number }
export type SceneEvent = { id: string; title: string; idx: number; source: string; chapterId: string }
export type Presentation = { id: string; role: string; readerLabel: string; eventId?: string }
export type Card = {
  id: string
  ord: number
  title: string
  summary: string
  beat: string
  tension: number
  status: string
  bodyStart: number
  bodyEnd: number
  binding: string
  quote?: string
  presentations: Presentation[]
}
export type Page = {
  body?: string
  revision: string
  scenes: Card[]
  gaps: Span[]
  pending: string[]
  events: SceneEvent[]
  links: { sceneId: string; eventId: string; idx: number; chapterId: string; title: string; role: string }[]
}
export type Cause = { id: string; fromId: string; toId: string; kind: string; reason: string }
export const roles: Record<string, string> = {
  occurrence: '发生',
  discovery: '发现',
  mention: '提及',
  flashback: '回放',
}
export function moveScene(rows: Card[], from: number, to: number) {
  if (from < 0 || from >= rows.length || to < 0 || to >= rows.length || to === from) return []
  const ids = rows.map((r) => r.id)
  ids.splice(to, 0, ...ids.splice(from, 1))
  if (rows.some((r, i) => r.status === 'locked' && r.id !== ids[i])) throw Error('锁定场的位置不能改变')
  return ids
}
export function sceneState(e: Edge, ch: string, s: Card, after: boolean) {
  return (
    e.stages
      .filter((v) => v.chapterId !== ch || (v.sceneId && (v.ord < s.ord || (after && v.ord === s.ord))))
      .at(-1)?.value || '未知'
  )
}
export function rangeFromSelection(text: string, start: number, end: number) {
  return { start: Array.from(text.slice(0, start)).length, end: Array.from(text.slice(0, end)).length }
}
export function mergePair(parts: Part[], i: number) {
  const a = parts[i]!,
    b = parts[i + 1]!
  return [
    ...parts.slice(0, i),
    { ...a, end: b.end, summary: [a.summary, b.summary].filter(Boolean).join('；') },
    ...parts.slice(i + 2),
  ]
}
