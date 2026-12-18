<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { api, readSSE, type AgentThread, type Chapter } from '../../api'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

const work = useWorkStore()
const citations = useCitationStore()
const agent = useAgentStore()
// An author may browse a later chapter while drafting an earlier one.
const basket = computed(() => citations.items.map(item => {
  if (item.kind !== 'relation') return item
  const rel = work.bundle?.relations?.find(r => 'rel:' + r.id === item.id)
  if (!rel) return item
  const name = (id: string) => work.characters.find(c => c.id === id)?.name || '?'
  const until = work.chapter?.idx ?? Infinity
  const stage = rel.stages?.filter(s => s.fromChapter < until).at(-1)
  const kind = stage?.value || rel.kind || '写作章前尚未建立'
  return { ...item, label: name(rel.fromId) + ' → ' + name(rel.toId) + ' · ' + kind }
}))
const instruction = ref('')
const abort = ref<AbortController | null>(null)
const chatEl = ref<HTMLElement | null>(null)

const canRun = computed(() => !!work.bundle && !agent.running)
const locked = computed(() => work.chapter?.status === 'confirmed')

/** 占位随中栏 midView；只改提示，不改指示内容、不锁工具。见 Agent执行器设计 §3.1 */
const placeholder = computed(() => {
  switch (work.midView) {
    case 'setup':
      return '例如：定调改成都市悬疑，30 章，15 万字；或把文风改成冷静克制'
    case 'cast':
      return '例如：在角色库增加程野（法医）、林晚（记者）；或给××补一句简介'
    case 'structure':
      return '例如：补全第 1 章章纲；或按章纲拆成 5 场（plan_scenes，结果在故事板改）'
    case 'storyboard':
      return '例如：平行推演两套场景方案；或给第 2 场后插过渡；或只起草第 3 场'
    case 'write':
      return '例如：按引用扩写码头一夜；或续写到文件袋拆开'
    case 'timeline':
      return '例如：说明××与××首次同场应在第几章；或标出时间线空档'
    case 'canvas':
    default:
      return '例如：框选角色后写他们在××的一夜；或说明两人关系'
  }
})

async function scrollChat() {
  await nextTick()
  const el = chatEl.value
  if (el) el.scrollTop = el.scrollHeight
}

watch(
  () => [agent.steps.length, agent.preview.length],
  () => {
    void scrollChat()
  },
)

watch(
  () => agent.pendingInstruction,
  (text) => {
    if (!text) return
    instruction.value = text
    const auto = agent.pendingAutoRun
    agent.pendingInstruction = ''
    agent.pendingAutoRun = false
    if (auto) {
      void nextTick(() => {
        if (canRun.value && instruction.value.trim()) void run()
      })
    }
  },
)

async function run() {
  if (!work.bundle) return
  if (!instruction.value.trim() && !citations.items.length) {
    agent.error = '请输入指示，或先放入引用再执行。'
    return
  }
  const sent = instruction.value.trim()
  instruction.value = ''
  agent.running = true
  agent.resetRun()
  abort.value?.abort()
  abort.value = new AbortController()
  try {
    if (!agent.threadId) {
      const th = await api.post<AgentThread>('/api/v1/agent/threads', {
        workId: work.bundle.id,
        chapterId: work.chapter?.id || '',
      })
      agent.threadId = th.id
    }
    await readSSE(
      `/api/v1/agent/threads/${agent.threadId}/run`,
      {
        chapterId: work.chapter?.id || '',
        writingChapterIndex: work.chapter?.idx || 0,
        instruction: sent,
        citationIds: citations.items.map((c) => c.id),
      },
      (event, data) => {
        if (event === 'step') agent.steps.push({ kind: data.kind || 'step', text: data.text || '' })
        if (event === 'tool') {
          const label =
            data.status === 'call'
              ? `→ ${data.name}${data.summary ? ' · ' + data.summary : ''}`
              : data.status === 'err'
                ? `✗ ${data.name}：${data.summary || '失败'}`
                : `✓ ${data.name}：${data.summary || '完成'}`
          agent.steps.push({ kind: 'tool', text: label })
        }
        if (event === 'delta') agent.preview += data.text || ''
        if (event === 'draft') {
          agent.draftId = data.draftId || ''
          agent.draftSceneId = data.sceneId || ''
          if (data.content) agent.preview = data.content
        }
        if (event === 'done') {
          if (data.mutated) agent.mutated = true
        }
        if (event === 'error') agent.error = data.message || '执行失败'
      },
      abort.value.signal,
    )
    if (agent.mutated && work.bundle) {
      await work.load(work.bundle.id)
      agent.bumpContent()
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') agent.error = e.message || String(e)
  } finally {
    agent.running = false
  }
}

function stop() {
  abort.value?.abort()
}

async function accept(mode: 'append' | 'replace') {
  if (!agent.draftId) return
  // 场景草稿：服务端按 sceneId 拼入 bodyRange，mode 忽略
  const res = await api.post<{ chapter: Chapter }>(`/api/v1/agent/drafts/${agent.draftId}/accept`, {
    mode: agent.draftSceneId ? 'replace' : mode,
  })
  work.replaceChapter(res.chapter)
  work.midView = 'write'
  if (work.bundle) await work.load(work.bundle.id)
  agent.draftId = ''
  agent.draftSceneId = ''
  agent.bumpContent()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    if (canRun.value) void run()
  }
}
</script>

<template>
  <aside class="agent agent-dock">
    <div class="agent-head">
      <span class="pane-h" style="padding: 0">AGENT</span>
      <span class="hint" v-if="agent.running">执行中…</span>
      <span style="flex: 1" />
      <template v-if="agent.draftId">
        <template v-if="agent.draftSceneId">
          <button type="button" :disabled="locked" @click="accept('replace')">写入本场</button>
        </template>
        <template v-else>
          <button class="ghost" type="button" :disabled="locked" @click="accept('append')">写入本章</button>
          <button class="ghost" type="button" :disabled="locked" @click="accept('replace')">覆盖本章</button>
        </template>
      </template>
      <button v-if="agent.running" class="ghost" type="button" @click="stop">停止</button>
    </div>

    <div ref="chatEl" class="agent-chat">
      <p v-if="agent.error" class="err" style="padding: 0">{{ agent.error }}</p>
      <div v-for="(s, i) in agent.steps" :key="i" class="step">{{ s.text }}</div>
      <div v-if="agent.preview" class="preview">{{ agent.preview }}</div>
      <p v-else-if="!agent.steps.length" class="hint">
        步骤与回复会出现在这里。在下方输入指示后点右下角执行（Ctrl+Enter）。
      </p>
      <p v-if="agent.draftId && !locked" class="hint">
        {{ agent.draftSceneId ? '有单场正文草稿，点「写入本场」拼入该场景区间。' : '有正文草稿待采纳，可用上方「写入/覆盖本章」。' }}
      </p>
      <p v-if="locked" class="hint">本章已确认。可继续执行其他操作；写入正文须先「重开修改」。</p>
    </div>

    <div class="agent-composer">
      <div class="chips">
        <span v-if="!citations.items.length" class="hint">引用：画布框选、正文划词、章节/地点/事件</span>
        <span v-for="c in basket" :key="c.id" class="chip" :title="c.preview || c.label">
          {{ c.label }}
          <button type="button" @click="citations.remove(c.id)">×</button>
        </span>
      </div>
      <div class="composer-box">
        <textarea
          v-model="instruction"
          rows="3"
          :placeholder="placeholder"
          @keydown="onKeydown"
        />
        <button
          class="composer-send"
          type="button"
          :disabled="!canRun"
          title="执行（Ctrl+Enter）"
          @click="run"
        >
          {{ agent.running ? '…' : '执行' }}
        </button>
      </div>
    </div>
  </aside>
</template>
