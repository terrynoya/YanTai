import { defineStore } from 'pinia'
import { ref } from 'vue'

export type Step = { kind: string; text: string }

export const useAgentStore = defineStore('agent', () => {
  const threadId = ref('')
  const running = ref(false)
  const steps = ref<Step[]>([])
  const preview = ref('')
  const draftId = ref('')
  /** 非空表示当前草稿来自 draft_scene_body，采纳时写入该场区间 */
  const draftSceneId = ref('')
  const error = ref('')
  const mutated = ref(false)
  /** Agent 写库成功后递增，章纲/角色台等监听此值刷新 */
  const contentRev = ref(0)
  /** 外部（章纲等）预填到输入框的指示，AgentPane 消费后清空 */
  const pendingInstruction = ref('')
  /** 与 pendingInstruction 配套：填入后是否立刻执行 */
  const pendingAutoRun = ref(false)

  function resetRun() {
    steps.value = []
    preview.value = ''
    draftId.value = ''
    draftSceneId.value = ''
    error.value = ''
    mutated.value = false
  }

  function bumpContent() {
    contentRev.value += 1
  }

  function prefillInstruction(text: string, autoRun = false) {
    pendingAutoRun.value = autoRun
    pendingInstruction.value = text
  }

  /** 一键起草：预填指示并自动跑 Agent */
  function requestDraft(instruction: string) {
    prefillInstruction(instruction, true)
  }

  return {
    threadId,
    running,
    steps,
    preview,
    draftId,
    draftSceneId,
    error,
    mutated,
    contentRev,
    pendingInstruction,
    pendingAutoRun,
    resetRun,
    bumpContent,
    prefillInstruction,
    requestDraft,
  }
})
