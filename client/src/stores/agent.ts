import { defineStore } from 'pinia'
import { ref } from 'vue'

export type Step = { kind: string; text: string }

export const useAgentStore = defineStore('agent', () => {
  const threadId = ref('')
  const running = ref(false)
  const steps = ref<Step[]>([])
  const preview = ref('')
  const draftId = ref('')
  const error = ref('')
  const mutated = ref(false)

  function resetRun() {
    steps.value = []
    preview.value = ''
    draftId.value = ''
    error.value = ''
    mutated.value = false
  }

  return { threadId, running, steps, preview, draftId, error, mutated, resetRun }
})
