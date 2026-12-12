import { defineStore } from 'pinia'
import { ref } from 'vue'

export type Step = { kind: string; text: string }
export type Bind = {
  writingChapter: number
  chapterTitle: string
  chapterStatus: string
  prevConfirmed?: { idx: number; title: string }
  futureSkipped: number
  citations: { id: string; name: string; pending: boolean; frozen: string[] }[]
  text: string
}

export const useAgentStore = defineStore('agent', () => {
  const threadId = ref('')
  const running = ref(false)
  const steps = ref<Step[]>([])
  const preview = ref('')
  const draftId = ref('')
  const error = ref('')
  const bind = ref<Bind | null>(null)

  function resetRun() {
    steps.value = []
    preview.value = ''
    draftId.value = ''
    error.value = ''
    bind.value = null
  }

  return { threadId, running, steps, preview, draftId, error, bind, resetRun }
})
