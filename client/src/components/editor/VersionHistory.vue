<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, type Chapter, type ChapterVersion, type DiffSpan } from '../../api'
import { countWords, formatCount } from '../../lib/wordCount'

const props = defineProps<{
  chapterId: string
  currentBody: string
  locked: boolean
}>()
const emit = defineEmits<{ restored: [chapter: Chapter] }>()

const tab = ref<'diff' | 'history'>('diff')
const layout = ref<'side' | 'unified'>('side')
const onlyChanges = ref(false)
const versions = ref<(ChapterVersion & { chars?: number })[]>([])
const fromId = ref('')
const toId = ref('current')
const spans = ref<DiffSpan[]>([])
const added = ref(0)
const deleted = ref(0)
const same = ref(false)
const err = ref('')
const loading = ref(false)
const historyId = ref('')
const historyBody = ref('')
const saving = ref(false)
const restoring = ref(false)

const sourceLabel: Record<string, string> = {
  confirm: '确认',
  reopen: '重开前',
  restore: '回滚前',
  'before-accept': '写入前',
  'before-work-restore': '作品恢复前',
  canvas_revision: '画布改稿',
  manual: '手动保存',
  current: '当前正文',
}

function labelOf(v: { source?: string; createdAt?: string; chars?: number }) {
  const src = sourceLabel[v.source || ''] || v.source || '版本'
  const t = (v.createdAt || '').replace('T', ' ').slice(0, 16)
  const n = v.chars != null ? ` · ${formatCount(v.chars)}字` : ''
  return `${src} · ${t}${n}`
}

async function loadList() {
  if (!props.chapterId) return
  const res = await api.get<{ items: (ChapterVersion & { chars?: number })[] }>(
    `/api/v1/chapters/${props.chapterId}/versions`,
  )
  versions.value = res.items || []
  if (!fromId.value && versions.value[0]) fromId.value = versions.value[0].id
  if (!historyId.value && versions.value[0]) historyId.value = versions.value[0].id
}

async function loadDiff() {
  if (!props.chapterId) return
  loading.value = true
  err.value = ''
  try {
    const q = new URLSearchParams()
    if (fromId.value) q.set('from', fromId.value)
    if (toId.value && toId.value !== 'current') q.set('to', toId.value)
    const res = await api.get<{ spans: DiffSpan[]; added: number; deleted: number; same: boolean }>(
      `/api/v1/chapters/${props.chapterId}/diff?${q.toString()}`,
    )
    spans.value = res.spans || []
    added.value = res.added || 0
    deleted.value = res.deleted || 0
    same.value = !!res.same
  } catch (e: any) {
    err.value = e.message || String(e)
    spans.value = []
  } finally {
    loading.value = false
  }
}

async function loadHistory() {
  if (!props.chapterId || !historyId.value) {
    historyBody.value = ''
    return
  }
  loading.value = true
  err.value = ''
  try {
    const v = await api.get<ChapterVersion & { body?: string }>(
      `/api/v1/chapters/${props.chapterId}/versions/${historyId.value}`,
    )
    historyBody.value = v.body || ''
  } catch (e: any) {
    err.value = e.message || String(e)
    historyBody.value = ''
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  await loadList()
  await loadDiff()
})
watch(
  () => props.chapterId,
  async () => {
    fromId.value = ''
    toId.value = 'current'
    historyId.value = ''
    await loadList()
    if (tab.value === 'diff') await loadDiff()
    else await loadHistory()
  },
)
watch([fromId, toId], () => {
  if (tab.value === 'diff') void loadDiff()
})
watch(historyId, () => {
  if (tab.value === 'history') void loadHistory()
})
watch(tab, (v) => {
  if (v === 'diff') void loadDiff()
  else void loadHistory()
})

type Row =
  | { kind: 'equal'; text: string }
  | { kind: 'add'; text: string }
  | { kind: 'del'; text: string }
  | { kind: 'change'; before: string; after: string }

const rows = computed(() => {
  const out: Row[] = []
  const list = spans.value
  for (let i = 0; i < list.length; i++) {
    const s = list[i]
    if (s.kind === 'del' && list[i + 1]?.kind === 'add') {
      out.push({ kind: 'change', before: s.text, after: list[i + 1].text })
      i++
      continue
    }
    out.push({ kind: s.kind, text: s.text })
  }
  return out
})

const visibleRows = computed(() => {
  if (!onlyChanges.value) return rows.value
  return rows.value.filter((r) => r.kind !== 'equal')
})

const hiddenEqual = computed(() => {
  if (!onlyChanges.value) return 0
  return rows.value.filter((r) => r.kind === 'equal').length
})

async function saveVersion() {
  if (!props.chapterId || saving.value) return
  saving.value = true
  err.value = ''
  try {
    await api.post(`/api/v1/chapters/${props.chapterId}/versions`, {})
    await loadList()
    if (tab.value === 'diff') await loadDiff()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = false
  }
}

async function restore(id: string) {
  if (!id || props.locked || restoring.value) return
  restoring.value = true
  err.value = ''
  try {
    const ch = await api.post<Chapter>(`/api/v1/chapters/${props.chapterId}/restore`, { versionId: id })
    emit('restored', ch)
    await loadList()
    await loadDiff()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    restoring.value = false
  }
}

function compareHistory() {
  if (!historyId.value) return
  fromId.value = historyId.value
  toId.value = 'current'
  tab.value = 'diff'
}

const historyChars = computed(() => countWords(historyBody.value))
</script>

<template>
  <div class="version-pane">
    <div class="version-bar">
      <button class="ghost" type="button" :class="{ active: tab === 'diff' }" @click="tab = 'diff'">对比</button>
      <button class="ghost" type="button" :class="{ active: tab === 'history' }" @click="tab = 'history'">历史</button>
      <span style="flex: 1" />
      <button class="ghost" type="button" :disabled="saving" @click="saveVersion">
        {{ saving ? '保存中…' : '保存此版本' }}
      </button>
    </div>
    <p v-if="err" class="err" style="padding: 0 12px">{{ err }}</p>

    <div v-if="tab === 'diff'" class="version-diff">
      <div class="version-toolbar">
        <label>
          改前
          <select v-model="fromId">
            <option v-for="v in versions" :key="v.id" :value="v.id">{{ labelOf(v) }}</option>
          </select>
        </label>
        <span class="hint">→</span>
        <label>
          改后
          <select v-model="toId">
            <option value="current">当前正文 · {{ formatCount(countWords(currentBody)) }}字</option>
            <option v-for="v in versions" :key="'to-' + v.id" :value="v.id">{{ labelOf(v) }}</option>
          </select>
        </label>
        <button class="ghost" type="button" :class="{ active: layout === 'side' }" @click="layout = 'side'">并排</button>
        <button class="ghost" type="button" :class="{ active: layout === 'unified' }" @click="layout = 'unified'">合一</button>
        <label class="hint"><input v-model="onlyChanges" type="checkbox" /> 只看改动</label>
      </div>
      <p v-if="!versions.length" class="hint" style="padding: 8px 12px">
        还没有历史版本。写入/覆盖正文、确认、重开或点「保存此版本」后会出现。
      </p>
      <p v-else class="version-stats">
        <template v-if="same">这两份正文相同。</template>
        <template v-else>改后多 {{ formatCount(added) }} 字 · 少 {{ formatCount(deleted) }} 字</template>
        <template v-if="hiddenEqual"> · 已折叠相同 {{ hiddenEqual }} 段</template>
      </p>
      <p v-if="loading" class="hint" style="padding: 8px 12px">载入对比…</p>
      <div v-else-if="layout === 'side'" class="diff-side">
        <div class="diff-col">
          <header>改前</header>
          <div class="diff-col-body">
            <template v-for="(r, i) in visibleRows" :key="'l' + i">
              <p v-if="r.kind === 'equal'" class="diff-equal">{{ r.text || ' ' }}</p>
              <p v-else-if="r.kind === 'del'" class="diff-del">{{ r.text || ' ' }}</p>
              <p v-else-if="r.kind === 'change'" class="diff-del">{{ r.before || ' ' }}</p>
              <p v-else class="diff-gap"> </p>
            </template>
          </div>
        </div>
        <div class="diff-col">
          <header>改后</header>
          <div class="diff-col-body">
            <template v-for="(r, i) in visibleRows" :key="'r' + i">
              <p v-if="r.kind === 'equal'" class="diff-equal">{{ r.text || ' ' }}</p>
              <p v-else-if="r.kind === 'add'" class="diff-add">{{ r.text || ' ' }}</p>
              <p v-else-if="r.kind === 'change'" class="diff-add">{{ r.after || ' ' }}</p>
              <p v-else class="diff-gap"> </p>
            </template>
          </div>
        </div>
      </div>
      <div v-else class="diff-unified">
        <template v-for="(r, i) in visibleRows" :key="'u' + i">
          <p v-if="r.kind === 'equal'" class="diff-equal">{{ r.text || ' ' }}</p>
          <template v-else-if="r.kind === 'change'">
            <p class="diff-del"><span class="diff-tag">−</span>{{ r.before || ' ' }}</p>
            <p class="diff-add"><span class="diff-tag">＋</span>{{ r.after || ' ' }}</p>
          </template>
          <p v-else-if="r.kind === 'del'" class="diff-del"><span class="diff-tag">−</span>{{ r.text || ' ' }}</p>
          <p v-else class="diff-add"><span class="diff-tag">＋</span>{{ r.text || ' ' }}</p>
        </template>
        <p v-if="!visibleRows.length && !loading" class="hint">没有可显示的差异。</p>
      </div>
    </div>

    <div v-else class="version-history">
      <aside class="version-list">
        <button
          v-for="v in versions"
          :key="v.id"
          type="button"
          class="version-item"
          :class="{ active: v.id === historyId }"
          @click="historyId = v.id"
        >
          <strong>{{ sourceLabel[v.source] || v.source }}</strong>
          <small>{{ (v.createdAt || '').replace('T', ' ').slice(0, 16) }} · {{ formatCount(v.chars || 0) }}字</small>
        </button>
        <p v-if="!versions.length" class="hint">还没有历史版本。</p>
      </aside>
      <div class="version-read">
        <div class="version-toolbar">
          <span class="hint">{{ formatCount(historyChars) }} 字</span>
          <span style="flex: 1" />
          <button class="ghost" type="button" :disabled="!historyId" @click="compareHistory">与当前对比</button>
          <button
            class="ghost"
            type="button"
            :disabled="locked || !historyId || restoring"
            @click="restore(historyId)"
          >
            {{ restoring ? '回滚中…' : '回滚为此稿' }}
          </button>
        </div>
        <p v-if="loading" class="hint" style="padding: 8px 12px">载入正文…</p>
        <article v-else class="version-body">{{ historyBody || '（空）' }}</article>
      </div>
    </div>
  </div>
</template>
