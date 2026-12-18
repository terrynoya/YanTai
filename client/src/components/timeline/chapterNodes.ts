import type { TimelineEvent } from './story'

export type Scene = {
  id: string
  chapterId: string
  ord: number
  title: string
  summary: string
  bodyStart: number
  bodyEnd: number
  verifiedText?: string
}
export type NodeRow = {
  key: string
  title: string
  text?: string
  start?: number
  event?: TimelineEvent
  cross?: boolean
  scene?: Scene
}
export type Section = { key: string; title: string; rows: NodeRow[] }

export function verifiedStart(e: TimelineEvent, text: string[], dirty: boolean) {
  const ev = e.story.evidence
  if (!ev?.quote || dirty || e.evidenceState !== 'bound' || !Number.isInteger(ev.start) || ev.start < 0)
    return
  const end = ev.start + Array.from(ev.quote).length
  if (end <= text.length && text.slice(ev.start, end).join('') === ev.quote) return ev.start
}

// EditorView normalizes CRLF and lone CR to LF. API offsets count original runes.
export function editorOffset(body: string, start: number) {
  return Array.from(Array.from(body).slice(0, start).join('').replace(/\r\n?/g, '\n')).length
}

export function bodyOffset(body: string, editorStart: number) {
  const text = Array.from(body)
  let i = 0
  for (let pos = 0; pos < editorStart && i < text.length; pos++, i++)
    if (text[i] === '\r' && text[i + 1] === '\n') i++
  return i
}

export function eventRow(event: TimelineEvent, start?: number): NodeRow {
  return { key: event.id, title: event.title || event.summary || '未命名事件', event, start }
}

export function chapterNodes(
  id: string,
  body: string,
  events: TimelineEvent[],
  scenes: Scene[],
  dirty: boolean,
) {
  const text = Array.from(body)
  const length = text.length
  const bound: NodeRow[] = [],
    stale: NodeRow[] = [],
    loose: NodeRow[] = []
  let plansCount = 0
  const seen = new Set<string>()
  for (const e of events) {
    if (e.chapterId !== id || seen.has(e.id) || ['confirm', 'plan'].includes(e.source)) continue
    seen.add(e.id)
    if (e.source === 'planned') plansCount++
    const start = verifiedStart(e, text, dirty)
    const list = start != null ? bound : e.story.evidence ? stale : loose
    list.push(eventRow(e, start))
  }
  const size = (r: NodeRow) => Array.from(r.event!.story.evidence!.quote).length
  bound.sort((a, b) => a.start! - b.start! || size(a) - size(b) || a.key.localeCompare(b.key))

  const { ordered, ranges } = verifiedScenes(id, text, scenes, dirty)

  const sections: Section[] = []
  let cursor = 0,
    paragraph = 0
  function segment(start: number, end: number, scene?: Scene) {
    if (start >= end) return
    let rows: NodeRow[] = []
    let sectionStart = start
    let title = scene ? '场景 · ' + scene.title : '正文'
    let part = start
    let groupStart = start
    // Split on paragraph boundaries, including the unmarked areas between scenes.
    for (let i = start; i < end; i++) {
      if (
        i + 1 < end &&
        text[i] !== '\n' &&
        !(i - part >= 800 && (/[。！？]/.test(text[i]) || i - part >= 999))
      )
        continue
      const raw = text.slice(part, i + 1).join('')
      const value = raw.trim()
      if (value) {
        paragraph++
        if (!scene && /^#{1,6}\s/.test(value)) {
          const previous = title
          title = value.replace(/^#+\s*/, '')
          if (rows.length) sections.push({ key: 'body:' + sectionStart, title: previous, rows })
          sectionStart = part
          rows = []
        }
        const before = cursor
        while (cursor < bound.length && bound[cursor].start! <= i) {
          const r = bound[cursor++]
          r.cross = !!scene && r.start! + size(r) > end
          rows.push(r)
        }
        if (before === cursor) {
          const offset = part + raw.length - raw.trimStart().length
          const sentence = value.match(/^[^。！？]*[。！？]/)?.[0] || value
          const previous = rows.at(-1)
          if (previous && !previous.event && i - groupStart < 1000) {
            previous.text += '\n' + value
          } else {
            groupStart = offset
            rows.push({
              key: 'p:' + id + ':' + offset,
              start: offset,
              text: value,
              title: '第 ' + paragraph + ' 段 · ' + Array.from(sentence).slice(0, 42).join(''),
            })
          }
        }
      }
      part = i + 1
    }
    while (cursor < bound.length && bound[cursor].start! < end) rows.push(bound[cursor++])
    if (rows.length) sections.push({ key: 'body:' + sectionStart, title, rows })
  }
  let pos = 0
  for (const scene of ranges) {
    segment(pos, scene.bodyStart)
    segment(scene.bodyStart, scene.bodyEnd, scene)
    pos = scene.bodyEnd
  }
  segment(pos, length)
  const plans = ordered
    .filter((s) => !ranges.includes(s))
    .map((scene) => ({
      key: 'scene:' + scene.id,
      title: scene.title,
      text: scene.summary,
      scene,
    }))
  if (plans.length) sections.push({ key: 'scenes', title: '场景计划 · 未核实正文范围', rows: plans })
  if (stale.length) sections.push({ key: 'stale', title: '待重绑', rows: stale })
  if (loose.length) sections.push({ key: 'loose', title: '尚未关联正文', rows: loose })
  return {
    sections,
    length,
    bound: bound.length,
    stale: stale.length,
    loose: loose.length,
    plans: plansCount,
  }
}

export function verifiedScenes(id: string, text: string[], scenes: Scene[], dirty: boolean) {
  const length = text.length
  const ordered = scenes.filter((s) => s.chapterId === id).sort((a, b) => a.ord - b.ord)
  let ranges = ordered
    .filter((s) => s.bodyStart !== 0 || s.bodyEnd !== 0)
    .sort((a, b) => a.bodyStart - b.bodyStart)
  if (
    dirty ||
    ranges.some(
      (s, i) =>
        !s.verifiedText ||
        s.bodyStart < 0 ||
        s.bodyStart >= s.bodyEnd ||
        s.bodyEnd > length ||
        (i > 0 && ranges[i - 1].bodyEnd > s.bodyStart) ||
        text.slice(s.bodyStart, s.bodyEnd).join('') !== s.verifiedText,
    )
  )
    ranges = []

  return { ordered, ranges }
}
