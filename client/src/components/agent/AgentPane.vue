<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { api, readSSE, type AgentThread, type Chapter } from '../../api'
import { tickLabel, type StoryTime, type Fact } from '../timeline/story'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import RelationPreview from '../story-canvas/RelationPreview.vue'
import type { Preview } from '../story-canvas/relation'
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

type Proposal = { base: string; label: string; args: Record<string, unknown>; impact: string[] | null }
const pending = ref<Proposal[]>([])
const committing = ref(false)
watch(() => work.bundle?.id, () => { pending.value = [] })

const fieldNames: Record<string, string> = {
  title: '标题', summary: '概述', planned: '计划', ord: '章内顺序', actorIds: '角色', quote: '原文',
  start: '原文起点', dueChapter: '预计回收章', note: '备注', by: '延期章数', index: '节点序号',
  line: '归属线', cross: '交汇线', time: '故事时间', place: '地点', cause: '原因', result: '结果',
  mentions: '提及', matches: '对应计划', matchState: '兑现状态', facts: '状态变化', eventId: '关联事件',
}
function details(p: Proposal) {
  const { story, ...rest } = p.args
  const fields = { ...rest, ...(story as Record<string, unknown>) }
  return Object.entries(fields).filter(([key]) => fieldNames[key]).map(([key, val]) => {
    function display(v: unknown): string {
      if (key === 'time' && v && typeof v === 'object') {
        const t = v as StoryTime
        if (t.anchor) {
          const anchor = work.bundle?.events?.find(e => e.id === t.anchor)?.title || t.anchor
          const relative: Record<string, string> = { before: '之前', after: '之后', same: '同时' }
          return anchor + ' · ' + (relative[t.mode] || `偏移 ${t.delta || 0} 分钟`)
        }
        if (t.start != null) return tickLabel(t.clock, t.start) + (t.end != null ? ' 至 ' + tickLabel(t.clock, t.end) : '')
        return t.raw || '待定位'
      }
      if (key === 'facts' && v && typeof v === 'object' && !Array.isArray(v)) {
        const f = v as Fact
        return [display(f.characterId), f.field, f.subject, f.value].filter(Boolean).join(' · ')
      }
      if (typeof v === 'boolean') return v ? '是' : '否'
      if (Array.isArray(v)) return v.map(display).join('、') || '清空'
      if (typeof v === 'string' && ['actorIds', 'mentions', 'matches', 'eventId', 'facts'].includes(key)) return work.characters.find(c => c.id === v)?.name ||
        work.bundle?.events?.find(e => e.id === v)?.title || v || '清空'
      if (typeof v === 'string') return v || '清空'
      return JSON.stringify(v)
    }
    return fieldNames[key] + ' · ' + display(val)
  })
}
function discard(index: number) {
  pending.value.splice(index, 1)
  agent.preview = pending.value.length ? `还有 ${pending.value.length} 项待确认` : '候选已放弃，时间线未改动。'
}
async function confirmTimeline() {
  const id = work.bundle?.id
  if (!id || agent.running || committing.value || !pending.value.length) return
  committing.value = true
  agent.error = ''
  try {
    const { count } = await api.post<{ count: number }>(`/api/v1/works/${id}/agent/timeline`, { items: pending.value })
    if (id !== work.bundle?.id) return
    pending.value = []
    agent.preview = `已保存 ${count} 项时间线变更。`
    agent.bumpContent()
    await work.refreshMetadata(id)
  } catch (e: any) {
    agent.error = e.message || String(e)
  } finally {
    committing.value = false
  }
}

const inCanvas = computed(() => work.midView === 'storyCanvas')
function emptyCanvasChat() {
  return { candidates: [] as Preview[], steps: [] as {kind:string;text:string}[], preview: '', error: '' }
}
const canvasChat = ref(emptyCanvasChat())
const chat = computed(() => inCanvas.value ? canvasChat.value : agent)
watch(() => [work.bundle?.id, work.storyCanvasView?.viewRevision, work.storyCanvasView?.browseChapterId, work.storyCanvasView?.relationId, work.storyCanvasView?.relationLens], () => {
  canvasChat.value = emptyCanvasChat()
})
const canRun = computed(() => (!inCanvas.value || !!work.storyCanvasView) && !!work.bundle && !agent.running && !committing.value && (inCanvas.value || !pending.value.length))
const locked = computed(() => work.chapter?.status === 'confirmed')

/** 占位随中栏 midView；只改提示，不改指示内容、不锁工具。见 Agent执行器设计 §3.1 */
const placeholder = computed(() => {
  switch (work.midView) {
    case 'setup':
      return '例如：定调改成都市悬疑，30 章，15 万字；或把文风改成冷静克制'
    case 'cast':
      if (work.relationView) return '例如：将这两人的关系改为第 2 章好友，第 6 章反目，原因是发现密信被调换'
      return '例如：在角色库增加程野（法医）、林晚（记者）；或给××补一句简介'
    case 'structure':
      return '例如：补全第 1 章章纲；或按章纲拆成 5 场（plan_scenes，结果在故事板改）'
    case 'storyboard':
      return '例如：平行推演两套场景方案；或给第 2 场后插过渡；或只起草第 3 场'
    case 'write':
      return '例如：按引用扩写码头一夜；或续写到文件袋拆开'
    case 'storyCanvas':
      return '可查共同事件或拆场。选中场景后可输入“改提纲”或“改写本场正文”。'
    case 'timeline':
      return '例如：根据本章原文提取时间线事件，或把选中的计划推迟一章'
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
  () => [chat.value.steps.length, chat.value.preview.length],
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
  if (!work.bundle || !canRun.value) return
  if (inCanvas.value && !instruction.value.trim()) {
    canvasChat.value.error = '请输入画布问题。'
    return
  }
  if (!instruction.value.trim() && !citations.items.length) {
    agent.error = '请输入指示，或先放入引用再执行。'
    return
  }
  const workId = work.bundle.id
  const canvas = inCanvas.value ? work.storyCanvasView : undefined
  const relationView = canvas ? undefined : work.relationView
  const sent = instruction.value.trim()
  instruction.value = ''
  let relationWrite = false
  agent.running = true
  if (canvas) canvasChat.value = emptyCanvasChat()
  else agent.resetRun()
  const output = canvas ? canvasChat.value : agent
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
        relationView,
        timelineView: canvas ? undefined : work.timelineView,
        storyCanvasView: canvas,
        citationIds: canvas ? [] : citations.items.map((c) => c.id),
      },
      (event, data) => {
        if (canvas && (canvasChat.value !== output || work.bundle?.id !== workId)) return
        if (event === 'step') output.steps.push({ kind: data.kind || 'step', text: data.text || '' })
        if (event === 'tool') {
          if (canvas && data.status === 'ok' && data.data?.revisionProposal && canvas.sceneId === work.storyCanvasView?.sceneId)
            work.canvasRevision = data.data.revisionProposal
          if (canvas && data.status === 'ok' && data.data?.relationProposal)
            canvasChat.value.candidates.push(data.data.relationProposal)
          if (!canvas && data.status === 'ok' && data.data?.timelineProposal && work.bundle?.id === workId)
            pending.value.push(data.data.timelineProposal)
          if (!canvas && data.name === 'save_relation' && data.status === 'ok' && data.data?.relation?.workId === work.bundle?.id) {
            relationWrite = true
            work.replaceRel(data.data.relation)
          }
          const label =
            data.status === 'call'
              ? `→ ${data.name}${data.summary ? ' · ' + data.summary : ''}`
              : data.status === 'err'
                ? `✗ ${data.name}：${data.summary || '失败'}`
                : `✓ ${data.name}：${data.summary || '完成'}`
          output.steps.push({ kind: 'tool', text: label })
        }
        if (event === 'delta') output.preview += data.text || ''
        if (!canvas && event === 'draft') {
          agent.draftId = data.draftId || ''
          agent.draftSceneId = data.sceneId || ''
          if (data.content) agent.preview = data.content
        }
        if (!canvas && event === 'done') {
          if (data.mutated) agent.mutated = true
        }
        if (event === 'error') output.error = data.message || '执行失败'
      },
      abort.value.signal,
    )
    if (!canvas && agent.mutated && work.bundle?.id === workId) {
      if (!relationWrite) await work.refreshMetadata(workId)
      agent.bumpContent()
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') output.error = e.message || String(e)
    else if (!canvas) await persistPreview()
  } finally {
    agent.running = false
  }
}

function stop() {
  abort.value?.abort()
}

async function persistPreview() {
  const content = agent.preview
  if (!content.trim() || !work.bundle || !work.chapter) return
  try {
    const row = await api.post<{ id: string; sceneId?: string }>('/api/v1/agent/drafts', {
      id: agent.draftId || undefined,
      threadId: agent.threadId,
      workId: work.bundle.id,
      chapterId: work.chapter.id,
      sceneId: agent.draftSceneId || undefined,
      content,
    })
    agent.draftId = row.id
    if (row.sceneId) agent.draftSceneId = row.sceneId
  } catch {
    /* 采纳时仍会带上预览正文 */
  }
}

async function accept(mode: 'append' | 'replace') {
  await persistPreview()
  if (!agent.draftId) return
  // 场景草稿：服务端按 sceneId 拼入 bodyRange，mode 忽略
  const res = await api.post<{ chapter: Chapter }>(`/api/v1/agent/drafts/${agent.draftId}/accept`, {
    mode: agent.draftSceneId ? 'replace' : mode,
    content: agent.preview,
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
      <template v-if="(agent.draftId || agent.preview) && !inCanvas">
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
      <template v-if="inCanvas">
        <RelationPreview v-for="(item,i) in canvasChat.candidates" :key="item.previewId" :candidate="item" @cancel="canvasChat.candidates.splice(i,1)" @done="canvasChat.candidates=[]"/>
      </template>
      <p v-if="chat.error" class="err" style="padding: 0">{{ chat.error }}</p>
      <div v-for="(s, i) in chat.steps" :key="i" class="step">{{ s.text }}</div>
      <div v-if="chat.preview" class="preview">{{ chat.preview }}</div>
      <p v-else-if="!chat.steps.length" class="hint">
        步骤与回复会出现在这里。在下方输入指示后点右下角执行（Ctrl+Enter）。
      </p>
      <section v-if="pending.length && !inCanvas" class="timeline-changes">
        <strong>时间线候选 · 尚未保存</strong>
        <article v-for="(p, i) in pending" :key="i">
          <b>{{ p.label }}</b>
          <div v-for="line in details(p)" :key="line">{{ line }}</div>
          <div v-if="p.impact?.length" class="hint">影响 · {{ p.impact.join('、') }}</div>
          <button class="ghost" :disabled="agent.running || committing" @click="discard(i)">放弃此项</button>
        </article>
        <button :disabled="agent.running || committing" @click="confirmTimeline">确认保存 {{ pending.length }} 项</button>
        <button class="ghost" :disabled="agent.running || committing" @click="pending = []; agent.preview = '候选已放弃，时间线未改动。'">全部放弃</button>
      </section>
      <p v-if="(agent.draftId || agent.preview) && !locked && !inCanvas" class="hint">
        {{ agent.draftSceneId ? '有单场正文草稿，点「写入本场」拼入该场景区间。' : '有正文草稿待采纳，可用上方「写入/覆盖本章」。' }}
      </p>
      <p v-if="locked && !inCanvas" class="hint">本章已确认。可继续执行其他操作；写入正文须先「重开修改」。</p>
    </div>

    <div class="agent-composer">
      <div v-if="inCanvas" class="hint">画布候选需确认 · 改稿仅限已绑定场景</div>
      <div v-else class="chips">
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

<style scoped>
.timeline-changes { margin: 12px 0; overflow-wrap: anywhere; font-size: 13px; line-height: 1.65; }
.timeline-changes article { margin: 8px 0; padding: 10px; background: rgba(120,130,140,.09); border-radius: 8px; }
.timeline-changes button { margin: 5px 5px 0 0; }
</style>
