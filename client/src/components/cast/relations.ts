import type { Appearance, Character, Relation, RelationStage } from '../../api'

export type Scope = 'all' | 'through' | 'here'
export type Relationship = Relation & { history: RelationStage[]; changed: boolean; offstage: boolean }

export function projectCast(
  people: Character[],
  links: Relation[],
  appearances: Appearance[],
  scope: Scope,
  chapter?: { id: string; idx: number },
) {
  const end = scope === 'all' || !chapter ? Infinity : chapter.idx
  const available = new Set(people.filter((c) => c.status !== 'ignored').map((c) => c.id))
  const apps = appearances.filter(
    (a) => a.count > 0 && (scope === 'here' && chapter ? a.chapterId === chapter.id : a.idx <= end),
  )
  const visible = new Set(apps.map((a) => a.characterId))
  const relations: Relationship[] = []
  for (const link of links) {
    if (!available.has(link.fromId) || !available.has(link.toId) || link.fromId === link.toId) continue
    const history = (link.stages || [])
      .filter((s) => s.fromChapter <= end)
      .sort((a, b) => a.fromChapter - b.fromChapter)
    if (link.kind)
      history.unshift({ id: '', chapterId: '', fromChapter: 0, value: link.kind, note: link.note })
    const latest = history.at(-1)
    if (!latest) continue
    const changed = scope !== 'all' && !!chapter && latest.chapterId === chapter.id
    const offstage = scope === 'here' && (!visible.has(link.fromId) || !visible.has(link.toId))
    if (offstage && !changed) continue
    if (scope === 'through') {
      visible.add(link.fromId)
      visible.add(link.toId)
    }
    relations.push({
      ...link,
      stages: history.filter((s) => s.id),
      history,
      kind: latest.value,
      note: latest.note || '',
      changed,
      offstage,
    })
  }
  relations.sort(
    (a, b) =>
      Number(b.changed) - Number(a.changed) || b.history.at(-1)!.fromChapter - a.history.at(-1)!.fromChapter,
  )
  return {
    apps,
    relations,
    people: people.filter((c) => available.has(c.id) && (scope === 'all' || visible.has(c.id))),
  }
}
