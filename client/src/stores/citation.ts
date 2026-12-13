import { defineStore } from 'pinia'
import { ref } from 'vue'

export type CitationKind = 'character' | 'relation' | 'passage' | 'location' | 'event' | 'chapter'

export type Citation = {
  id: string
  kind: CitationKind
  label: string
  preview?: string
}

export const useCitationStore = defineStore('citation', () => {
  const items = ref<Citation[]>([])

  function upsert(c: Citation) {
    const i = items.value.findIndex((x) => x.id === c.id)
    if (i >= 0) items.value[i] = c
    else items.value.push(c)
  }

  function remove(id: string) {
    items.value = items.value.filter((x) => x.id !== id)
  }

  function clear() {
    items.value = []
  }

  function fromSelection(ids: string[], resolve: (id: string) => Citation | null) {
    for (const id of ids) {
      const c = resolve(id)
      if (c) upsert(c)
    }
  }

  function addPassage(chapterId: string, chapterIdx: number, from: number, to: number, text: string) {
    const clip = text.replace(/\s+/g, ' ').trim()
    if (!clip || to <= from) return
    const label = clip.length > 18 ? `选区·第${chapterIdx}章「${clip.slice(0, 18)}…」` : `选区·第${chapterIdx}章「${clip}」`
    upsert({
      id: `passage:${chapterId}:${from}:${to}`,
      kind: 'passage',
      label,
      preview: clip.slice(0, 120),
    })
  }

  return { items, upsert, remove, clear, fromSelection, addPassage }
})
