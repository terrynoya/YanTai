<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api } from '../../api'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type SceneUnit = {
  id: string
  chapterId: string
  ord: number
  title: string
  summary: string
  beat: string
  tension: number
  tags: string[]
  castIds: string[]
  placeNames: string[]
  castNames?: string[]
  targetWords: number
  status: string
  bodyStart?: number
  bodyEnd?: number
  _expanded?: boolean
  _dirty?: boolean
}

type ForkScene = {
  id?: string
  title: string
  summary: string
  beat?: string
  tension?: number
  targetWords?: number
}
type Fork = {
  chapterId: string
  chapter: number
  label: string
  note?: string
  scenes: ForkScene[]
  baseline?: ForkScene[]
}
type ForkProposal = {
  id: string
  kind: string
  text: string
  chapter: number
  chapterId?: string
  fork?: Fork
}

const work = useWorkStore()
const agent = useAgentStore()
const citations = useCitationStore()

const scenes = ref<SceneUnit[]>([])
const stale = ref(false)
const chapterWords = ref(0)
const err = ref('')
const saving = ref('')
const dragId = ref('')
const dropOverId = ref('')
const forks = ref<ForkProposal[]>([])

const chapter = computed(() => work.chapter)
const lockedChapter = computed(() => chapter.value?.status === 'confirmed')

function charName(id: string) {
  return work.characters.find((c) => c.id === id && c.status !== 'ignored')?.name || ''
}

function castMembers(s: SceneUnit) {
  const ids = s.castIds || []
  if (ids.length) {
    return ids.map((id) => ({ id, name: charName(id) || id }))
  }
  return (s.castNames || [])
    .map((name) => {
      const ch = work.characters.find((c) => c.name === name && c.status !== 'ignored')
      return { id: ch?.id || '', name }
    })
    .filter((x) => x.name)
}

const cursorSceneId = computed(() => {
  const off = work.cursorRune
  if (off == null || off < 0) return ''
  for (const s of scenes.value) {
    const a = s.bodyStart || 0
    const b = s.bodyEnd || 0
    if (b > a && off >= a && off < b) return s.id
  }
  return ''
})

const dimming = computed(() => !!(work.focusCastId || cursorSceneId.value))

function sceneHasCast(s: SceneUnit, id: string) {
  return !!(id && (s.castIds || []).includes(id))
}

async function loadForks() {
  if (!work.bundle || !chapter.value?.id) {
    forks.value = []
    return
  }
  try {
    const res = await api.get<{ items: ForkProposal[] }>(`/api/v1/works/${work.bundle.id}/proposals`)
    forks.value = (res.items || []).filter(
      (p) => p.kind === 'scene_fork' && (p.chapterId === chapter.value?.id || p.chapter === chapter.value?.idx) && p.fork,
    )
  } catch {
    forks.value = []
  }
}

function forkRows(p: ForkProposal) {
  const next = p.fork?.scenes || []
  const cur = scenes.value
  const n = Math.max(next.length, cur.length)
  const rows: { i: number; cur?: SceneUnit; next?: ForkScene }[] = []
  for (let i = 0; i < n; i++) {
    rows.push({ i, cur: cur[i], next: next[i] })
  }
  return rows
}

function clipLine(s: string, n = 48) {
  const t = (s || '').trim()
  if (!t) return '—'
  return t.length > n ? t.slice(0, n) + '…' : t
}

async function acceptFork(id: string, ords?: number[]) {
  saving.value = id
  err.value = ''
  try {
    await api.post(`/api/v1/proposals/${id}/accept`, ords?.length ? { ords } : {})
    agent.bumpContent()
    await load()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

async function rejectFork(id: string) {
  saving.value = id
  err.value = ''
  try {
    await api.post(`/api/v1/proposals/${id}/reject`)
    agent.bumpContent()
    await loadForks()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

function askFork() {
  if (!chapter.value) return
  citations.upsert({
    id: `chapter:${chapter.value.id}`,
    kind: 'chapter',
    label: `第${chapter.value.idx}章·${chapter.value.title || '本章'}`,
  })
  agent.prefillInstruction(
    `为第${chapter.value.idx}章做 2 套平行场景方案，必须调用 fork_scenes（variants 两套），禁止 plan_scenes 直接写库。每套 4～6 场，label 短、summary 写具体事件 80–200 字。`,
  )
}

function focusName() {
  if (!work.focusCastId) return ''
  return charName(work.focusCastId) || '角色'
}

function clipSummary(s: string, n = 72) {
  const t = (s || '').trim()
  if (!t) return '（无摘要）'
  return t.length > n ? t.slice(0, n) + '…' : t
}

function normalize(row: SceneUnit, expanded?: boolean): SceneUnit {
  return {
    ...row,
    title: row.title || '',
    summary: row.summary || '',
    beat: row.beat || '',
    tension: row.tension || 0,
    tags: row.tags || [],
    castIds: row.castIds || [],
    placeNames: row.placeNames || [],
    castNames: row.castNames || [],
    targetWords: row.targetWords || 0,
    status: row.status || 'draft',
    _expanded: expanded ?? false,
    _dirty: false,
  }
}

async function load() {
  if (!work.bundle || !chapter.value?.id) {
    scenes.value = []
    stale.value = false
    forks.value = []
    return
  }
  err.value = ''
  const prevExpand: Record<string, boolean> = {}
  for (const s of scenes.value) {
    if (s._expanded) prevExpand[s.id] = true
  }
  try {
    const res = await api.get<{
      items: SceneUnit[]
      stale?: boolean
      chapterWords?: number
    }>(`/api/v1/works/${work.bundle.id}/scenes?chapterId=${encodeURIComponent(chapter.value.id)}`)
    chapterWords.value = res.chapterWords || 0
    stale.value = !!res.stale
    scenes.value = (res.items || [])
      .slice()
      .sort((a, b) => a.ord - b.ord)
      .map((s) => normalize(s, !!prevExpand[s.id]))
    await loadForks()
  } catch (e: any) {
    err.value = e.message || String(e)
    scenes.value = []
  }
}

async function saveScene(s: SceneUnit) {
  if (!work.bundle) return
  saving.value = s.id
  err.value = ''
  try {
    const updated = await api.post<SceneUnit>(`/api/v1/works/${work.bundle.id}/scenes`, {
      id: s.id,
      chapterId: s.chapterId,
      title: s.title,
      summary: s.summary,
      beat: s.beat,
      tension: s.tension || 0,
      tags: s.tags || [],
      castIds: s.castIds || [],
      placeNames: s.placeNames || [],
      targetWords: s.targetWords || 0,
      status: s.status || 'draft',
      ord: s.ord,
    })
    scenes.value = scenes.value.map((x) =>
      x.id === s.id ? normalize({ ...x, ...updated }, x._expanded) : x,
    )
    agent.bumpContent()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

async function addScene() {
  if (!work.bundle || !chapter.value?.id) return
  saving.value = 'new'
  err.value = ''
  try {
    const created = await api.post<SceneUnit>(`/api/v1/works/${work.bundle.id}/scenes`, {
      chapterId: chapter.value.id,
      title: `场景${scenes.value.length + 1}`,
      summary: '',
      status: 'draft',
      tags: [],
      castIds: [],
      placeNames: [],
    })
    scenes.value = [...scenes.value, normalize(created, true)]
    agent.bumpContent()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

async function removeScene(s: SceneUnit) {
  if (!work.bundle) return
  if (s.status === 'locked') {
    err.value = '场景已锁定'
    return
  }
  saving.value = s.id
  try {
    await api.delete(`/api/v1/scenes/${s.id}`)
    scenes.value = scenes.value.filter((x) => x.id !== s.id).map((x, i) => ({ ...x, ord: i }))
    agent.bumpContent()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

async function reorderByIds(ids: string[]) {
  if (!work.bundle || !chapter.value?.id) return
  saving.value = 'reorder'
  try {
    const res = await api.post<{ items: SceneUnit[] }>(`/api/v1/works/${work.bundle.id}/scenes/reorder`, {
      chapterId: chapter.value.id,
      ids,
    })
    const expand = Object.fromEntries(scenes.value.map((s) => [s.id, !!s._expanded]))
    scenes.value = (res.items || []).map((s, i) => normalize({ ...s, ord: i }, expand[s.id]))
    agent.bumpContent()
  } catch (e: any) {
    err.value = e.message || String(e)
    await load()
  } finally {
    saving.value = ''
  }
}

function onDragStart(s: SceneUnit, e: DragEvent) {
  if (s.status === 'locked') {
    e.preventDefault()
    return
  }
  dragId.value = s.id
  e.dataTransfer?.setData('text/plain', s.id)
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
}

function onDragOver(s: SceneUnit, e: DragEvent) {
  e.preventDefault()
  dropOverId.value = s.id
}

function onDragLeave(s: SceneUnit) {
  if (dropOverId.value === s.id) dropOverId.value = ''
}

async function onDrop(s: SceneUnit, e: DragEvent) {
  e.preventDefault()
  const from = dragId.value || e.dataTransfer?.getData('text/plain') || ''
  dragId.value = ''
  dropOverId.value = ''
  if (!from || from === s.id) return
  const list = scenes.value.map((x) => x.id)
  const fi = list.indexOf(from)
  const ti = list.indexOf(s.id)
  if (fi < 0 || ti < 0) return
  list.splice(fi, 1)
  list.splice(ti, 0, from)
  await reorderByIds(list)
}

function onDragEnd() {
  dragId.value = ''
  dropOverId.value = ''
}

async function allocateWords() {
  if (!work.bundle || !chapter.value?.id) return
  saving.value = 'alloc'
  try {
    const res = await api.post<{ items: SceneUnit[]; chapterWords: number }>(
      `/api/v1/works/${work.bundle.id}/scenes/allocate`,
      { chapterId: chapter.value.id, mode: 'tension' },
    )
    chapterWords.value = res.chapterWords || chapterWords.value
    const expand = Object.fromEntries(scenes.value.map((s) => [s.id, !!s._expanded]))
    scenes.value = (res.items || []).map((s) => normalize(s, expand[s.id]))
    agent.bumpContent()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

async function ackStale() {
  if (!work.bundle || !chapter.value?.id) return
  try {
    await api.post(`/api/v1/works/${work.bundle.id}/scenes/ack-stale`, { chapterId: chapter.value.id })
    stale.value = false
  } catch (e: any) {
    err.value = e.message || String(e)
  }
}

function draftScene(s: SceneUnit) {
  if (!chapter.value || agent.running || lockedChapter.value) return
  work.chapterId = chapter.value.id
  citations.upsert({
    id: `chapter:${chapter.value.id}`,
    kind: 'chapter',
    label: `第${chapter.value.idx}章·${chapter.value.title}`,
  })
  work.midView = 'write'
  agent.requestDraft(
    `只重写第${chapter.value.idx}章场景「${s.title}」（sceneId=${s.id}），必须调用 draft_scene_body；目标约 ${s.targetWords || 800} 字。`,
  )
}

function draftChapter() {
  if (!chapter.value || agent.running || lockedChapter.value) return
  citations.upsert({
    id: `chapter:${chapter.value.id}`,
    kind: 'chapter',
    label: `第${chapter.value.idx}章·${chapter.value.title}`,
  })
  work.midView = 'write'
  const n = scenes.value.length
  agent.requestDraft(
    n > 0
      ? `按第${chapter.value.idx}章章纲与场景链（${n} 场）起草正文，必须调用 draft_chapter_body。`
      : `按第${chapter.value.idx}章章纲起草正文，必须调用 draft_chapter_body。（尚无场景）`,
  )
}

function openStructure() {
  work.midView = 'structure'
}

function markDirty(s: SceneUnit) {
  s._dirty = true
}

onMounted(load)
watch(() => work.bundle?.id, load)
watch(() => work.chapterId, load)
watch(() => agent.contentRev, load)
watch(
  () => work.midView,
  (v) => {
    if (v === 'storyboard') void load()
  },
)
</script>

<template>
  <div class="storyboard">
    <div class="storyboard-bar">
      <div class="storyboard-title">
        <strong>故事板</strong>
        <span v-if="chapter" class="hint">
          第{{ chapter.idx }}章 · {{ chapter.title || '未命名' }}
          <template v-if="scenes.length"> · {{ scenes.length }} 场</template>
          <template v-if="chapterWords"> · 章约 {{ chapterWords }} 字</template>
        </span>
        <span v-else class="hint">请先在左栏选择一章</span>
        <span v-if="work.focusCastId" class="sb-focus">
          聚光 · {{ focusName() }}
          <button class="ghost" type="button" @click="work.setFocusCast('')">取消</button>
        </span>
        <span v-else-if="cursorSceneId" class="hint">正文光标所在场已点亮</span>
      </div>
      <span style="flex: 1" />
      <button class="ghost" type="button" @click="openStructure">章纲列表</button>
      <button
        class="ghost"
        type="button"
        :disabled="!chapter || agent.running"
        title="多套候选进建议队列，不直接改当前链"
        @click="askFork"
      >
        平行推演
      </button>
      <button
        class="ghost"
        type="button"
        :disabled="!chapter || !scenes.length || !!saving"
        @click="allocateWords"
      >
        分配字数
      </button>
      <button type="button" :disabled="!chapter || !!saving" @click="addScene">+ 场景</button>
      <button
        type="button"
        :disabled="!chapter || lockedChapter || agent.running"
        @click="draftChapter"
      >
        起草整章
      </button>
    </div>

    <p v-if="err" class="err" style="padding: 0 12px">{{ err }}</p>

    <div v-if="stale" class="scene-stale" style="margin: 0 12px 10px">
      <strong>场景链已更新</strong>
      <span>正文仍是旧结构。</span>
      <button type="button" class="ghost" :disabled="agent.running" @click="draftChapter">整章重起草</button>
      <button type="button" class="ghost" @click="ackStale">忽略</button>
    </div>

    <div v-if="forks.length" class="fork-list">
      <article v-for="p in forks" :key="p.id" class="fork-card">
        <header class="fork-head">
          <strong>{{ p.fork?.label || '场景方案' }}</strong>
          <span class="hint">{{ p.fork?.scenes?.length || 0 }} 场 · 未写库</span>
          <span v-if="p.fork?.note" class="hint">{{ p.fork.note }}</span>
          <span style="flex: 1" />
          <button type="button" :disabled="!!saving" @click="acceptFork(p.id)">采用整表</button>
          <button class="ghost" type="button" :disabled="!!saving" @click="rejectFork(p.id)">丢弃</button>
        </header>
        <div class="fork-grid">
          <div class="fork-col-h">现用</div>
          <div class="fork-col-h">方案</div>
          <div />
          <template v-for="row in forkRows(p)" :key="p.id + '-' + row.i">
            <div class="fork-cell" :class="{ miss: !row.cur }">
              <em>{{ row.i + 1 }}</em>
              {{ clipLine(row.cur?.title || '') }}
              <small>{{ clipLine(row.cur?.summary || '', 72) }}</small>
            </div>
            <div class="fork-cell next" :class="{ miss: !row.next }">
              <em>{{ row.i + 1 }}</em>
              {{ clipLine(row.next?.title || '') }}
              <small>{{ clipLine(row.next?.summary || '', 72) }}</small>
            </div>
            <button
              class="ghost"
              type="button"
              :disabled="!!saving || !row.next"
              title="只替换这一场（按序）"
              @click="acceptFork(p.id, [row.i])"
            >
              换本场
            </button>
          </template>
        </div>
      </article>
    </div>

    <p v-if="chapter && !scenes.length" class="hint" style="padding: 16px 12px">
      本章还没有场景。点「+ 场景」，或到章纲用「Agent 拆场」。左→右顺序即正文顺序。
    </p>

    <div v-else class="storyboard-strip" @dragend="onDragEnd">
      <article
        v-for="(s, i) in scenes"
        :key="s.id"
        class="sb-card"
        :class="{
          dragging: dragId === s.id,
          over: dropOverId === s.id && dragId !== s.id,
          locked: s.status === 'locked',
          thin: (s.summary || '').trim().length > 0 && (s.summary || '').trim().length < 40,
          expanded: s._expanded,
          lit: sceneHasCast(s, work.focusCastId),
          'cursor-lit': cursorSceneId === s.id,
          dim: dimming && !sceneHasCast(s, work.focusCastId) && cursorSceneId !== s.id,
        }"
        draggable="true"
        @dragstart="onDragStart(s, $event)"
        @dragover="onDragOver(s, $event)"
        @dragleave="onDragLeave(s)"
        @drop="onDrop(s, $event)"
      >
        <header class="sb-card-head" @click="s._expanded = !s._expanded">
          <span class="sb-ord">{{ i + 1 }}</span>
          <strong class="sb-title">{{ s.title || '未命名' }}</strong>
          <span v-if="s.targetWords" class="sb-badge">{{ s.targetWords }} 字</span>
          <span v-if="s.tension" class="sb-badge">张力 {{ s.tension }}</span>
        </header>

        <p v-if="!s._expanded" class="sb-summary">{{ clipSummary(s.summary) }}</p>

        <div v-if="castMembers(s).length" class="sb-cast">
          <button
            v-for="m in castMembers(s)"
            :key="m.id || m.name"
            type="button"
            class="sb-chip"
            :class="{ on: m.id && m.id === work.focusCastId }"
            :disabled="!m.id"
            @click.stop="m.id && work.toggleFocusCast(m.id)"
          >
            {{ m.name }}
          </button>
        </div>

        <div v-if="s._expanded" class="sb-edit" @click.stop>
          <input
            v-model="s.title"
            placeholder="场景短名"
            :disabled="s.status === 'locked'"
            @input="markDirty(s)"
          />
          <textarea
            v-model="s.summary"
            rows="4"
            placeholder="本场发生什么（建议 80–200 字）"
            :disabled="s.status === 'locked'"
            @input="markDirty(s)"
          />
          <div class="sb-meta">
            <input
              v-model="s.beat"
              placeholder="节拍"
              :disabled="s.status === 'locked'"
              @input="markDirty(s)"
            />
            <label>
              张力
              <select v-model.number="s.tension" :disabled="s.status === 'locked'" @change="markDirty(s)">
                <option :value="0">—</option>
                <option v-for="n in 5" :key="n" :value="n">{{ n }}</option>
              </select>
            </label>
            <label>
              字数
              <input
                v-model.number="s.targetWords"
                type="number"
                min="0"
                step="100"
                style="width: 70px"
                :disabled="s.status === 'locked'"
                @input="markDirty(s)"
              />
            </label>
            <select v-model="s.status" @change="markDirty(s)">
              <option value="draft">草稿</option>
              <option value="ready">就绪</option>
              <option value="locked">锁定</option>
            </select>
          </div>
          <div class="form-row" style="flex-wrap: wrap; gap: 6px; margin-top: 8px">
            <button type="button" :disabled="saving === s.id || !s._dirty" @click="saveScene(s)">保存</button>
            <button
              class="ghost"
              type="button"
              :disabled="agent.running || lockedChapter"
              @click="draftScene(s)"
            >
              起草本场
            </button>
            <button
              class="ghost"
              type="button"
              :disabled="saving === s.id || s.status === 'locked'"
              @click="removeScene(s)"
            >
              删除
            </button>
          </div>
        </div>
        <p v-else class="sb-hint hint">拖动排序 · 点击展开</p>
      </article>
    </div>
  </div>
</template>
