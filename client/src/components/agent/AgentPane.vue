<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, readSSE, type AgentThread, type Chapter } from '../../api'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

const work = useWorkStore()
const citations = useCitationStore()
const agent = useAgentStore()
const instruction = ref('')
const abort = ref<AbortController | null>(null)

const canRun = computed(() => !!work.bundle && !agent.running)
const locked = computed(() => work.chapter?.status === 'confirmed')

async function run() {
  if (!work.bundle || !work.chapter) return
  agent.running = true
  agent.resetRun()
  abort.value?.abort()
  abort.value = new AbortController()
  try {
    if (!agent.threadId) {
      const th = await api.post<AgentThread>('/api/v1/agent/threads', {
        workId: work.bundle.id,
        chapterId: work.chapter.id,
      })
      agent.threadId = th.id
    }
    await readSSE(
      `/api/v1/agent/threads/${agent.threadId}/run`,
      {
        chapterId: work.chapter.id,
        writingChapterIndex: work.chapter.idx,
        instruction: instruction.value,
        citationIds: citations.items.map((c) => c.id),
        maxChars: 1800,
        stage: 'write',
      },
      (event, data) => {
        if (event === 'bind') agent.bind = data
        if (event === 'step') agent.steps.push({ kind: data.kind, text: data.text })
        if (event === 'delta') agent.preview += data.text || ''
        if (event === 'draft') {
          agent.draftId = data.draftId
          if (data.content) agent.preview = data.content
        }
        if (event === 'error') agent.error = data.message || '生成失败'
      },
      abort.value.signal,
    )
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
  const res = await api.post<{ chapter: Chapter }>(`/api/v1/agent/drafts/${agent.draftId}/accept`, { mode })
  work.replaceChapter(res.chapter)
  work.midView = 'write'
  if (work.bundle) await work.load(work.bundle.id)
}

async function saveBody() {
  if (!work.chapter) return
  const ch = await api.put<Chapter>(`/api/v1/chapters/${work.chapter.id}`, { body: work.chapter.body })
  work.replaceChapter(ch)
  if (work.bundle) await work.load(work.bundle.id)
}
</script>

<template>
  <aside class="pane agent">
    <div class="pane-h">AGENT · 始终在侧</div>
    <div class="side-section task-list">
      <div class="hint" style="margin-bottom: 6px">任务</div>
      <div v-if="agent.running" class="item active">
        <span>生成第{{ work.chapter?.idx || '?' }}章预览</span>
        <small>进行中</small>
      </div>
      <div v-else-if="agent.draftId" class="item">
        <span>预览待写入本章</span>
        <small>待采纳</small>
      </div>
      <p v-else class="hint">没有进行中的生成</p>
    </div>
    <div class="chips">
      <span v-if="!citations.items.length" class="hint">在画布拖出选框，角色会进入引用篮。服务端会重新读库快照。</span>
      <span v-for="c in citations.items" :key="c.id" class="chip">
        {{ c.label }}
        <button type="button" @click="citations.remove(c.id)">×</button>
      </span>
    </div>
    <div class="composer">
      <textarea v-model="instruction" placeholder="本章任务，例如：扩写灯塔一夜，保持两人尚未摊牌。" />
      <div class="form-row">
        <button :disabled="!canRun" type="button" @click="run">生成预览</button>
        <button v-if="agent.running" class="ghost" type="button" @click="stop">停止</button>
        <button class="ghost" type="button" :disabled="!agent.draftId || locked" @click="accept('append')">写入本章</button>
        <button class="ghost" type="button" :disabled="!agent.draftId || locked" @click="accept('replace')">覆盖本章</button>
      </div>
      <p v-if="locked" class="hint">本章已确认。预览可继续生成，但须先「重开修改」才能写入正文。</p>
    </div>
    <p v-if="agent.error" class="err">{{ agent.error }}</p>
    <div class="think">
      <div v-if="agent.bind" class="bind">{{ agent.bind.text }}</div>
      <div v-for="(s, i) in agent.steps" :key="i" class="step">{{ s.text }}</div>
      <div v-if="agent.preview" class="preview">{{ agent.preview }}</div>
      <p v-else class="hint">思考与预览会出现在这里。生成不会自动覆盖正文。</p>
    </div>
    <div class="side-section">
      <button class="ghost" type="button" :disabled="locked" @click="saveBody">保存手改正文</button>
    </div>
  </aside>
</template>
