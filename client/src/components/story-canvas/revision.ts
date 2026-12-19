export type Impact = {
  key: string
  label: string
  reason: string
  possible: boolean
  sceneId?: string
  eventId?: string
  chapterId: string
}
export type Revision = {
  previewId: string
  name: string
  summary: string
  start: number
  end: number
  original: string
  locked: boolean
  block: string
  facts: string[]
  impacts: Impact[]
  expiresAt: string
  stale: boolean
  input: {
    chapterId: string
    sceneId: string
    summary: string
    revision: string
    throughChapterId: string
    constraints: string
    forbidden: string
    relationId: string
    relationValue: string
  }
  items: { id: string; targetId: string; requires: string[]; before: string; after: string; reason: string }[]
  diff: { kind: string; text: string }[] | null
}
export type ReviewState = {
  previousSummary?: string
  previousText?: string
  currentBody?: string
  context: Revision
  preview?: Revision
  undoId?: string
  conflict?: boolean
  reviews: { target: string; decision: string; reason: string }[]
}
export type Receipt = { changeId: string; bodyChanged: boolean; chapterId: string; undoOf?: string }
export type Pending = {
  undo: string
  payload: { requestId: string; previewId?: string; selectedItemIds?: string[]; keepDifferences?: string[] }
}
export const names: Record<string, string> = { outline: '场景提纲', body: '本场正文', turn: '场末关系' }
export function missingDependencies(v: Revision, selected: string[]) {
  return v.items
    .filter((i) => selected.includes(i.id))
    .flatMap((i) => i.requires.filter((k) => !selected.includes(k)))
}
export function availableImpacts(v: Revision, selected: string[]) {
  return v.impacts.filter(
    (i) =>
      !(i.key === 'body' && selected.includes('body')) &&
      !(i.key === 'relation:' + v.input.relationId && selected.includes('turn')) &&
      (!i.key.startsWith('evidence:') || selected.includes('body')),
  )
}
