import { defineStore } from 'pinia'
import { ref } from 'vue'

export type Citation = { id: string; kind: 'character' | 'relation'; label: string }

export const useCitationStore = defineStore('citation', () => {
  const items = ref<Citation[]>([])

  function upsert(c: Citation) {
    if (!items.value.some((x) => x.id === c.id)) items.value.push(c)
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

  return { items, upsert, remove, clear, fromSelection }
})
