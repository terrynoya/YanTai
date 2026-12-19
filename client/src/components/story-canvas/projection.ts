import type { StoryThread } from '../../api'
import type { StoryTime } from '../timeline/story'

export type ChapterInfo = { id: string; idx: number; title: string; summary: string }
export type Track = { id: string; name: string; pinned: boolean }
export type Beat = {
  id: string
  chapterId: string
  ord: number
  title: string
  summary: string
  source: string
  actorIds: string[]
  mentionIds: string[]
  evidenceState: string
  time: StoryTime
  timing: { clock: string; start: number | null; end: number | null; rank: number }
  anchorTitle?: string
  place: string
  line: string
  matchState?: string
}
export type Projection = {
  workId: string
  chapters: ChapterInfo[]
  tracks: Track[]
  events: Beat[]
  appearances: { chapterId: string; characterId: string; count: number }[]
  threads: StoryThread[]
  turns: { fromId: string; toId: string; value: string; note: string; chapterId: string }[]
  prevCursor?: string
  nextCursor?: string
  viewRevision: string
}
export type Excerpt = {
  state: string
  chapterId: string
  start: number
  end: number
  quote: string
  prefix: string
  suffix: string
  bodyVersion: string
}
export type Entry = {
  chapterId?: string
  eventId?: string
  person?: string
  range?: { start: number; end: number }
}
export const planned = (e: Beat) => e.source === 'planned'
export function projectChapter(d: Projection, ch: ChapterInfo, focus: string[]) {
  const all = d.events.filter((e) => e.chapterId === ch.id)
  const events = all.filter(
    (e) => !focus.length || focus.some((id) => e.actorIds.includes(id) || e.mentionIds.includes(id)),
  )
  const shared =
    focus.length === 2
      ? events.filter((e) => !planned(e) && focus.every((id) => e.actorIds.includes(id)))
      : []
  const present = new Set(
    d.appearances.filter((a) => a.chapterId === ch.id && a.count > 0).map((a) => a.characterId),
  )
  const byPerson = new Map<string, Beat[]>()
  for (const e of events) {
    const ids = new Set([...e.actorIds, ...e.mentionIds])
    if (!ids.size) ids.add('')
    for (const id of ids) {
      const row = byPerson.get(id) ?? []
      row.push(e)
      byPerson.set(id, row)
      if (!planned(e) && e.actorIds.includes(id)) present.add(id)
    }
  }
  const turns = d.turns.filter(
    (t) => t.chapterId === ch.id && focus.every((id) => t.fromId === id || t.toId === id),
  )
  const apart = focus.length === 2 && !shared.length && focus.every((id) => present.has(id))
  return { ch, events, byPerson, shared, apart, turns, present }
}

// Interval coloring keeps simultaneous cross-track joins on distinct x coordinates.
export function joins(events: Beat[], rows: Track[]) {
  const order = new Map(rows.map((p, i) => [p.id, i]))
  const lanes: number[] = []
  return events
    .map((e) => {
      const positions = e.actorIds.flatMap((id) => (order.has(id) ? [order.get(id)!] : []))
      return { e, top: Math.min(...positions), bottom: Math.max(...positions) }
    })
    .filter((x) => x.bottom > x.top)
    .sort((a, b) => a.top - b.top)
    .map((x) => {
      let lane = lanes.findIndex((end) => end < x.top)
      if (lane === -1) lane = lanes.length
      lanes[lane] = x.bottom
      return { ...x, lane }
    })
}

export function timeSort(a: Beat, b: Beat) {
  const x = a.timing,
    y = b.timing
  if (x.start == null || y.start == null) return Number(x.start == null) - Number(y.start == null)
  return x.clock.localeCompare(y.clock) || x.start - y.start
}
export function evidenceMatches(body: string, e: Excerpt) {
  if (e.state !== 'bound' || e.start < 0 || e.end <= e.start) return false
  const chars = Array.from(body)
  const text = chars.slice(e.start, e.end)
  return (
    e.end <= chars.length &&
    (text.length > 400 ? text.slice(0, 400).join('') + '…' : text.join('')) === e.quote
  )
}
