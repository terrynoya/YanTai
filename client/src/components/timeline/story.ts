export type Evidence = { start: number; quote: string; hash: string }
export type StoryTime = {
  mode: string; raw: string; clock: string; start: number | null; end: number | null
  anchor: string; delta: number
}
export const fields = ['位置','身份','伤势','生死','持有物','关系','知情']
export type Fact = { characterId: string; field: string; subject: string; value: string }
export type Story = {
  mentions?: string[]; facts?: Fact[]
  time: StoryTime; line: string; cross: string[]; place: string; cause: string; result: string
  matches: string[]; matchState: string; evidence?: Evidence
}
export type TimelineEvent = {
  chapterId: string; idx: number; ord: number; label: string; id: string; title: string; summary: string
  source: string; place: string; locationId: string; actorIds: string[] | null
  story: Story; evidenceState?: string
  timing: { clock: string; start: number | null; end: number | null; rank: number }
}
export const plan = (e: TimelineEvent) => ['plan', 'planned'].includes(e.source)
export const derived = (e: TimelineEvent) => ['plan', 'confirm'].includes(e.source)
export const lineOf = (e: TimelineEvent) => e.story.line || '主线'
export const emptyTime = (): StoryTime => ({ mode: 'unknown', raw: '', clock: '', start: null, end: null, anchor: '', delta: 0 })

export function tickLabel(clock: string, tick: number) {
  if (clock === 'date') return new Date(tick * 60000).toISOString().slice(0, 16).replace('T', ' ')
  if (clock !== 'day') return clock + ' · ' + tick
  const day = Math.floor(tick / 1440)
  const minute = tick - day * 1440
  return '第' + (day + 1) + '天 ' + String(Math.floor(minute / 60)).padStart(2, '0') + ':' + String(minute % 60).padStart(2, '0')
}

export function timeLabel(e: TimelineEvent) {
  const t = e.timing
  if (t.start == null) return e.story.time.raw || '待定位'
  const label = tickLabel(t.clock, t.start)
  return e.story.time.raw && !e.story.time.anchor ? e.story.time.raw : label
}

// Disjoint clocks stay separate. Overlapping intervals share a column without implying order.
export function storyColumns<T extends TimelineEvent>(items: T[]) {
  const clocks = new Map<string, T[]>()
  const pending: T[] = []
  for (const e of items) {
    if (e.timing.start == null) { pending.push(e); continue }
    const list = clocks.get(e.timing.clock) || []
    list.push(e)
    clocks.set(e.timing.clock, list)
  }
  const columns: { key: string; title: string; events: T[]; end: number }[] = []
  for (const [clock, list] of clocks) {
    let group: typeof columns[number] | undefined
    for (const e of list.sort((a,b) => a.timing.start! - b.timing.start!)) {
      const start = e.timing.start!
      if (!group || group.end <= start) {
        group = { key: clock + '/' + start, title: tickLabel(clock, start), events: [], end: start }
        columns.push(group)
      }
      group.events.push(e)
      group.end = Math.max(group.end, e.timing.end!)
    }
  }
  if (pending.length) columns.push({ key: 'pending', title: '待定位', events: pending.sort((a,b) => a.timing.rank - b.timing.rank), end: 0 })
  return columns
}
