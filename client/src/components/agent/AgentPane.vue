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
  if (!work.bundle) return
  if (!instruction.value.trim() && !citations.items.length) {
    agent.error = '请输入指示，或先放入引用再执行。'
    return
  }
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
        instruction: instruction.value.trim(),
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
  const res = await api.post<{ chapter: Chapter }>(`/api/v1/agent/drafts/${agent.draftId}/accept`, { mode })
  work.replaceChapter(res.chapter)
  work.midView = 'write'
  if (work.bundle) await work.load(work.bundle.id)
  agent.draftId = ''
}
</script>

<template>
  <aside class="pane agent">
    <div class="pane-h">AGENT</div>
    <div class="chips">
      <span v-if="!citations.items.length" class="hint">
        引用：画布框选、正文划词、章节/地点/事件。材料边界靠芯片，不另开预告单。
      </span>
      <span v-for="c in citations.items" :key="c.id" class="chip" :title="c.preview || c.label">
        {{ c.label }}
        <button type="button" @click="citations.remove(c.id)">×</button>
      </span>
    </div>
    <div class="composer">
      <textarea
        v-model="instruction"
        placeholder="指示 Agent，例如：在角色库增加程野（法医）、林晚（记者）；或扩写码头一夜。"
        @keydown.ctrl.enter="run"
      />
      <div class="form-row">
        <button :disabled="!canRun" type="button" @click="run">执行</button>
        <button v-if="agent.running" class="ghost" type="button" @click="stop">停止</button>
        <button class="ghost" type="button" :disabled="!agent.draftId || locked" @click="accept('append')">
          写入本章
        </button>
        <button class="ghost" type="button" :disabled="!agent.draftId || locked" @click="accept('replace')">
          覆盖本章
        </button>
      </div>
      <p v-if="agent.draftId && !locked" class="hint">有正文草稿待采纳。</p>
      <p v-if="locked" class="hint">本章已确认。可继续执行其他操作；写入正文须先「重开修改」。</p>
    </div>
    <p v-if="agent.error" class="err">{{ agent.error }}</p>
    <div class="think">
      <div v-for="(s, i) in agent.steps" :key="i" class="step">{{ s.text }}</div>
      <div v-if="agent.preview" class="preview">{{ agent.preview }}</div>
      <p v-else-if="!agent.steps.length" class="hint">步骤与工具结果会出现在这里。</p>
    </div>
  </aside>
</template>
