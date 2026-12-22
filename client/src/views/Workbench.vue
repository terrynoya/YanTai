<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, type Character, type Chapter, type ChapterVersion, type DiffSpan, type ImportJob, type Page } from '../api'
import AgentPane from '../components/agent/AgentPane.vue'
import RelationCanvas from '../components/canvas/RelationCanvas.vue'
import { bodyOffset, editorOffset } from '../components/timeline/chapterNodes'
import BodyRail, { type RailNode } from '../components/editor/BodyRail.vue'
import ChapterBody from '../components/editor/ChapterBody.vue'
import BodyStats from '../components/editor/BodyStats.vue'
import ReadMode from '../components/editor/ReadMode.vue'
import CharacterDesk from '../components/cast/CharacterDesk.vue'
import WorkSetup from '../components/setup/WorkSetup.vue'
import ChapterStructure from '../components/structure/ChapterStructure.vue'
import SceneStoryboard from '../components/structure/SceneStoryboard.vue'
import StoryCanvas from '../components/story-canvas/StoryCanvas.vue'
import Timeline from '../components/timeline/Timeline.vue'
import { usePaneWidths } from '../composables/usePaneWidths'
import { rememberWork } from '../lastWork'
import { acquireLease, startLeaseHeartbeat, stopLeaseHeartbeat } from '../session'
import { useAgentStore } from '../stores/agent'
import { useCitationStore } from '../stores/citation'
import { useWorkStore } from '../stores/work'

const props = defineProps<{ workId?: string }>()
const route = useRoute()
const router = useRouter()
const work = useWorkStore()
const citations = useCitationStore()
const agent = useAgentStore()
const { widths: paneWidths, dragging: paneDragging, startDrag: startPaneDrag } = usePaneWidths()
const workbenchStyle = computed(() => ({
  gridTemplateColumns: `${paneWidths.value.left}px minmax(0, 1fr) ${paneWidths.value.right}px`,
  '--ne-left': `${paneWidths.value.left}px`,
  '--ne-right': `${paneWidths.value.right}px`,
}))
const canvas = ref<{
  addCharacter: (id: string) => void
  addLocation: (id: string) => void
  addEvent: (id: string) => void
} | null>(null)
const err = ref('')
const importText = ref('')
const copyrightAck = ref(false)
const importing = ref(false)
const importMsg = ref('')
const impact = ref('')
const showDiff = ref(false)
const spans = ref<DiffSpan[]>([])
const versions = ref<ChapterVersion[]>([])
const restoreId = ref('')
const searchQ = ref('')
const searchHits = ref<
  { kind: string; id: string; label: string; snippet: string; chapterId?: string; offset?: number; idx?: number }[]
>([])
const searchTimer = ref<number | null>(null)
const snapshots = ref<{ id: string; label: string; note: string; createdAt: string }[]>([])
const snapLabel = ref('')
const snapBusy = ref(false)
const overview = ref<{
  confirmedChapters: number
  draftChapters: number
  wordCount: number
  charactersActive: number
  charactersPinned: number
  charactersPending: number
  relations: number
  proposals: number
  locations: number
  events: number
  threadsOpen: number
  threadsDue: number
  threadsOverdue: number
  suggestWritingIdx: number
  debutOrder: { id: string; name: string; idx: number }[]
  neverAppeared: { id: string; name: string }[]
  hints: { kind: string; text: string }[]
} | null>(null)

const workId = () => props.workId || String(route.params.workId)
const locked = computed(() => work.chapter?.status === 'confirmed')
const castCount = computed(() => work.characters.filter((x) => x.status !== 'ignored').length)
const pendingCast = computed(
  () => work.characters.filter((x) => x.status === 'pending' || x.needsReview).length,
)
const railNodes = ref<RailNode[]>([])
const railActiveId = ref('')
const railCollapsed = ref(false)
const storyRef = ref<InstanceType<typeof StoryCanvas> | null>(null)
const deskRef = ref<InstanceType<typeof CharacterDesk> | null>(null)
const fromStory = ref(false)
watch(() => work.bundle?.id, () => { fromStory.value = false })
function showStory() {
  if (work.midView === 'storyCanvas') return
  const origin = work.midView
  const person = origin === 'cast' ? work.relationView?.characterId || deskRef.value?.selectedCharacter() : undefined
  const ev = origin === 'timeline' ? timelineRef.value?.selectedEvent() : undefined
  const range = origin === 'write' ? bodyRef.value?.selectedRange() : undefined
  const chapterId = ev?.chapterId || work.timelineView?.chapterId || work.relationView?.chapterId || work.chapter?.id
  work.midView = 'storyCanvas'
  if (!fromStory.value || origin !== 'write') {
    storyRef.value?.open({ chapterId, person, eventId: ev?.id, range })
  }
  fromStory.value = false
}
function readStory(id: string, start?: number, quote?: string) {
  void readTimeline(id, start, quote)
  returnTimeline.value = ''
  fromStory.value = true
}
function importStory() {
  document.querySelector<HTMLTextAreaElement>('.import-box')?.focus()
}
const timelineRef = ref<InstanceType<typeof Timeline> | null>(null)
const bodyRef = ref<InstanceType<typeof ChapterBody> | null>(null)
const readingOffset = ref(0)
const returnTimeline = ref('')
let savedPosition: { id: string; top: number; width: number } | undefined
watch(() => work.chapter?.id, () => { readingOffset.value = 0; returnTimeline.value = '' }, { flush:'sync' })
function dirtyChapter(id: string) {
  const c = work.bundle?.chapters.find(ch => ch.id === id)
  return !!c && originalBodies.has(c) && originalBodies.get(c) !== c.body
}
function expandTimeline() {
  const c = work.chapter
  if (!c) return
  const offset = bodyOffset(c.body, readingOffset.value)
  const position = bodyRef.value?.readingPosition()
  savedPosition = position && { ...position, id: c.id }
  const node = railNodes.value.find(n => n.id === railActiveId.value && n.kind === 'event' &&
    n.offsetQuality === 'exact' && n.offset === offset)
  timelineRef.value?.fromRail(c.id, offset, node?.id.slice(3))
}
async function readTimeline(id: string, start?: number, quote?: string, resume = false) {
  const c = work.bundle?.chapters.find(ch => ch.id === id)
  if (!c) return
  selectChapter(id, {openWrite: true})
  work.readMode = false
  returnTimeline.value = id
  if (start == null) return
  const offset = editorOffset(c.body, start)
  readingOffset.value = offset
  work.highlightOffset = offset
  await nextTick()
  requestAnimationFrame(() => {
    const atTarget = () => work.midView === 'write' && work.chapter?.id === id && work.highlightOffset === offset
    if (!atTarget()) return
    bodyRef.value?.scrollHit(quote?.replace(/\r\n?/g, '\n'), resume)
    const position = savedPosition
    if (resume && position?.id === id) requestAnimationFrame(() => {
      if (atTarget()) bodyRef.value?.resumeReading(position)
    })
  })
}

onMounted(async () => {
  try {
    rememberWork(workId())
    await acquireLease(workId(), true)
    startLeaseHeartbeat(workId())
    await work.load(workId())
    await loadVersions()
    await loadSnapshots()
    await loadOverview()
    await loadRail()
    const q = String(route.query.chapter || '')
    const nm = String(route.query.name || '')
    if (q && work.bundle?.chapters.some((c) => c.id === q)) {
      const ch = work.characters.find((x) => x.name === nm)
      work.jumpTo(q, ch ? labelsOf(ch) : nm ? [nm] : [])
    }
  } catch (e: any) {
    err.value = e.message || String(e)
  }
})

onUnmounted(stopLeaseHeartbeat)

watch(() => work.chapterId, () => {
  void loadVersions()
  void loadRail()
})

watch(
  () => [work.midView, work.bundle?.appearances?.length, work.bundle?.events?.length],
  () => {
    if (work.midView === 'write') void loadRail()
  },
)

const originalBodies = reactive(new WeakMap<Chapter, string>())
const dirtyBody = computed(() => {
  const ch = work.chapter
  return !!ch && originalBodies.has(ch) && originalBodies.get(ch) !== ch.body
})
function onBodyEdit(body: string) {
  const ch = work.chapter
  if (!ch) return
  if (!originalBodies.has(ch)) originalBodies.set(ch, ch.body)
  ch.body = body
}

const savingSelection = ref(false)
async function createSelectionEvent(payload: { start: number; quote: string; hash: string }) {
  const ch = work.chapter
  if (!ch || savingSelection.value) return
  savingSelection.value = true
  try {
    if (dirtyBody.value) {
      const body = ch.body
      await api.put<Chapter>(`/api/v1/chapters/${ch.id}`, { body, expectedBody: originalBodies.get(ch) })
      originalBodies.set(ch, body)
      if (work.chapter !== ch || ch.body !== body) return
    }
    await timelineRef.value?.fromSelection(ch.id, payload)
  } catch (e: any) {
    err.value = e.message || '保存正文失败'
  } finally {
    savingSelection.value = false
  }
}

let railRequest = 0
watch(() => agent.contentRev, () => { void loadRail() })
async function loadRail() {
  const request = ++railRequest
  if (!work.chapter) {
    railNodes.value = []
    railActiveId.value = ''
    return
  }
  try {
    const res = await api.get<{ nodes: RailNode[] }>(`/api/v1/chapters/${work.chapter.id}/rail`)
    if (request !== railRequest) return
    railNodes.value = res.nodes || []
    if (!railNodes.value.some((n) => n.id === railActiveId.value)) {
      railActiveId.value = railNodes.value[0]?.id || ''
    }
  } catch {
    if (request === railRequest) railNodes.value = []
  }
}

function nearestRailId(midOffset: number) {
  if (!railNodes.value.length) return ''
  let best = railNodes.value[0]
  let bestDist = Math.abs(best.offset - midOffset)
  for (const n of railNodes.value) {
    const d = Math.abs(n.offset - midOffset)
    if (d < bestDist) {
      best = n
      bestDist = d
    }
  }
  return best.id
}

function onBodyViewport(payload: { midOffset: number }) {
  if (work.midView !== 'write') return
  readingOffset.value = payload.midOffset
  const id = nearestRailId(payload.midOffset)
  if (id) railActiveId.value = id
}

function jumpRail(node: RailNode) {
  bodyRef.value?.noteExternalJump?.()
  showDiff.value = false
  work.highlightOffset = node.offset
  work.highlightLabels = node.actors?.length ? node.actors : node.title ? [node.title] : []
  readingOffset.value = node.offset
  railActiveId.value = node.id
}

function dropToCanvas(id: string) {
  work.midView = 'canvas'
  canvas.value?.addCharacter(id)
}

function dropLocation(id: string) {
  work.midView = 'canvas'
  canvas.value?.addLocation(id)
}

function dropEvent(id: string) {
  work.midView = 'canvas'
  canvas.value?.addEvent(id)
}

function citeLocation(id: string) {
  const loc = work.bundle?.locations?.find((x) => x.id === id)
  if (!loc) return
  citations.upsert({ id: `loc:${loc.id}`, kind: 'location', label: `地点·${loc.name}` })
}

function citeEvent(id: string) {
  const ev = work.bundle?.events?.find((x) => x.id === id)
  if (!ev) return
  citations.upsert({ id: `event:${ev.id}`, kind: 'event', label: `事件·${ev.title}` })
}

function citePassage(payload: { from: number; to: number; text: string }) {
  if (!work.chapter) return
  citations.addPassage(work.chapter.id, work.chapter.idx, payload.from, payload.to, payload.text)
}

function labelsOf(ch?: Character | null) {
  if (!ch) return [] as string[]
  let extra: string[] = []
  try {
    extra = JSON.parse(ch.aliasesJson || '[]')
  } catch {
    extra = []
  }
  return [ch.name, ...extra].filter(Boolean)
}

function jumpChar(ch: Character, chapterId?: string) {
  work.setFocusCast(ch.id)
  const apps = work.appearancesOf(ch.id)
  const ap = chapterId ? apps.find((a) => a.chapterId === chapterId) : apps[0]
  const target = ap?.chapterId || chapterId || apps[0]?.chapterId
  if (!target) return
  showDiff.value = false
  work.jumpTo(target, labelsOf(ch), ap?.offset)
}

const focusCastName = computed(() => {
  if (!work.focusCastId) return ''
  return work.characters.find((c) => c.id === work.focusCastId)?.name || '角色'
})

function citeChapter(ch: Chapter) {
  citations.upsert({
    id: `chapter:${ch.id}`,
    kind: 'chapter',
    label: `第${ch.idx}章·${ch.title}`,
    preview: (ch.summary || ch.body || '').replace(/\s+/g, ' ').slice(0, 120),
  })
}

function selectChapter(id: string, opts?: { openWrite?: boolean }) {
  if (!id) return
  if (work.midView === 'storyCanvas' && !opts?.openWrite) {
    storyRef.value?.open({ chapterId: id })
    return
  }
  work.chapterId = id
  work.highlightLabels = []
  work.highlightOffset = null
  showDiff.value = false
  impact.value = ''
  const stay =
    work.midView === 'storyCanvas' ||
    work.midView === 'structure' ||
    work.midView === 'storyboard' ||
    work.midView === 'timeline' ||
    work.midView === 'write' ||
    work.midView === 'cast' || work.midView === 'canvas'
  if (opts?.openWrite || !stay) {
    work.midView = 'write'
  }
}

function showWrite() {
  work.midView = 'write'
}

function setReadMode(on: boolean) {
  work.readMode = on
  if (on) showDiff.value = false
}

function draftCurrentChapter() {
  const ch = work.chapter
  if (!ch) {
    err.value = '请先选择一章'
    return
  }
  if (ch.status === 'confirmed') {
    err.value = '本章已确认。请先「重开修改」再起草。'
    return
  }
  if (agent.running) return
  citations.upsert({
    id: `chapter:${ch.id}`,
    kind: 'chapter',
    label: `第${ch.idx}章·${ch.title}`,
    preview: (ch.summary || ch.body || '').replace(/\s+/g, ' ').slice(0, 120),
  })
  const hasBody = !!(ch.body || '').trim()
  const tip = hasBody
    ? `按第${ch.idx}章章纲与场景链续写/扩写正文，必须调用 draft_chapter_body；尊重已有正文，按场景顺序推进。`
    : `按第${ch.idx}章章纲与场景链起草正文，必须调用 draft_chapter_body；情节按场景顺序展开。`
  agent.requestDraft(tip)
}

function showTimeline() {
  work.midView = 'timeline'
}

function showStructure() {
  work.midView = 'structure'
}

function showStoryboard() {
  work.midView = 'storyboard'
}

function showCast() {
  work.midView = 'cast'
}

function showSetup() {
  work.midView = 'setup'
}

const setupSummary = computed(() => {
  const b = work.bundle
  if (!b) return ''
  const parts: string[] = []
  if (b.genre) parts.push(b.genre)
  if (b.chapterCount) parts.push(`${b.chapterCount} 章`)
  if (b.targetWords) parts.push(`目标 ${(b.targetWords / 10000).toFixed(b.targetWords % 10000 ? 1 : 0)} 万字`)
  else if (b.wordCount) parts.push(`${b.wordCount} 字`)
  if (b.wordsPerChapter) parts.push(`约 ${b.wordsPerChapter} 字/章`)
  return parts.join(' · ') || '未定调'
})

async function addPage() {
  if (!work.bundle) return
  const n = work.bundle.pages.length + 1
  const p = await api.post<Page>(`/api/v1/works/${work.bundle.id}/pages`, { title: '关系 ' + n, kind: 'relation' })
  work.replacePage(p)
  work.pageId = p.id
  work.midView = 'canvas'
}

async function addChapter() {
  if (!work.bundle) return
  const ch = await api.post<Chapter>(`/api/v1/works/${work.bundle.id}/chapters`, {})
  work.replaceChapter(ch)
  work.chapterId = ch.id
  work.midView = 'write'
}

async function pumpImport(body: { text?: string; copyrightAck?: boolean; jobId?: string }) {
  if (!work.bundle) return
  let job = await api.post<ImportJob>(`/api/v1/works/${work.bundle.id}/import`, body)
  importMsg.value = job.note || `切章 ${job.doneParts}/${job.totalParts}`
  while (job.status !== 'done' && job.status !== 'failed') {
    job = await api.post<ImportJob>(`/api/v1/works/${work.bundle.id}/import`, { jobId: job.id })
    importMsg.value = job.note || `切章 ${job.doneParts}/${job.totalParts}`
  }
  await work.load(work.bundle.id)
  if (job.status === 'failed') {
    importMsg.value = job.error || job.note || httperrResume()
    return
  }
  importText.value = ''
  if (job.nameCount > 0) {
    await router.push(`/w/${work.bundle.id}/review`)
  }
}

function httperrResume() {
  return '导入可从中断处继续'
}

async function runImport() {
  if (!work.bundle) return
  importing.value = true
  importMsg.value = ''
  try {
    await pumpImport({ text: importText.value, copyrightAck: copyrightAck.value })
  } catch (e: any) {
    importMsg.value = e.message || String(e)
  } finally {
    importing.value = false
  }
}

async function continueImport() {
  const job = work.bundle?.importJob
  if (!job?.id) return
  importing.value = true
  try {
    await pumpImport({ jobId: job.id })
  } catch (e: any) {
    importMsg.value = e.message || String(e)
  } finally {
    importing.value = false
  }
}

async function pickFile(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  if (!file) return
  importText.value = await file.text()
}

async function confirmChapter() {
  if (!work.chapter) return
  const res = await api.post<{
    chapter: Chapter
    impact: { laterConfirmed: number; note: string; events?: number; ledger?: number; proposals?: number; places?: number; threads?: number }
  }>(`/api/v1/chapters/${work.chapter.id}/confirm`)
  work.replaceChapter(res.chapter)
  const bits = [res.impact.note]
  if (res.impact.ledger) bits.push(`入账 ${res.impact.ledger} 条出场。`)
  if (res.impact.proposals) bits.push(`建议 ${res.impact.proposals} 条。`)
  if (res.impact.places) bits.push(`地点 ${res.impact.places} 处。`)
  if (res.impact.threads) bits.push(`线索建议 ${res.impact.threads} 条。`)
  if (res.impact.laterConfirmed) bits.push(`后续已确认 ${res.impact.laterConfirmed} 章。`)
  impact.value = bits.join(' ')
  await work.load(workId())
  await loadVersions()
  await loadOverview()
  work.midView = 'timeline'
}

async function reopenChapter() {
  if (!work.chapter) return
  const res = await api.post<{
    chapter: Chapter
    impact: {
      laterConfirmed: number
      laterTitles?: string[]
      ledgerRows?: number
      events?: number
      openThreads?: number
      hasOutline?: boolean
      note: string
    }
  }>(`/api/v1/chapters/${work.chapter.id}/reopen`)
  work.replaceChapter(res.chapter)
  const bits = [res.impact.note]
  if (res.impact.laterTitles?.length) bits.push(`后续确认章：${res.impact.laterTitles.join('、')}`)
  else if (res.impact.laterConfirmed) bits.push(`后续已确认 ${res.impact.laterConfirmed} 章。`)
  if (res.impact.ledgerRows) bits.push(`依赖本章账本 ${res.impact.ledgerRows} 条。`)
  if (res.impact.events) bits.push(`事件 ${res.impact.events} 条。`)
  if (res.impact.openThreads) bits.push(`本章种下未收回线索 ${res.impact.openThreads} 条。`)
  if (res.impact.hasOutline) bits.push(`已有章纲，改文后请核对节拍。`)
  impact.value = bits.join(' ')
}

async function toggleDiff() {
  if (!work.chapter) return
  showDiff.value = !showDiff.value
  if (showDiff.value) {
    work.readMode = false
    const res = await api.get<{ spans: DiffSpan[] }>(`/api/v1/chapters/${work.chapter.id}/diff`)
    spans.value = res.spans || []
  }
}

async function loadVersions() {
  if (!work.chapter) return
  const res = await api.get<{ items: ChapterVersion[] }>(`/api/v1/chapters/${work.chapter.id}/versions`)
  versions.value = res.items || []
  restoreId.value = versions.value[0]?.id || ''
}

async function restoreVersion() {
  if (!work.chapter || !restoreId.value) return
  const ch = await api.post<Chapter>(`/api/v1/chapters/${work.chapter.id}/restore`, { versionId: restoreId.value })
  work.replaceChapter(ch)
  impact.value = '已回滚到所选版本。确认稿须先重开修改。'
  await loadVersions()
  await loadRail()
}

function scheduleSearch() {
  if (searchTimer.value) window.clearTimeout(searchTimer.value)
  searchTimer.value = window.setTimeout(() => {
    void runSearch()
  }, 280)
}

async function runSearch() {
  if (!work.bundle) return
  const q = searchQ.value.trim()
  if (!q) {
    searchHits.value = []
    return
  }
  const res = await api.get<{ items: typeof searchHits.value }>(
    `/api/v1/works/${work.bundle.id}/search?q=${encodeURIComponent(q)}`,
  )
  searchHits.value = res.items || []
}

function openSearchHit(hit: (typeof searchHits.value)[0]) {
  if (hit.kind === 'character') {
    const ch = work.characters.find((x) => x.id === hit.id)
    if (ch) jumpChar(ch, hit.chapterId)
    return
  }
  if (hit.kind === 'location') {
    citeLocation(hit.id)
    work.midView = 'timeline'
    return
  }
  if (hit.kind === 'event') {
    if (hit.chapterId) selectChapter(hit.chapterId)
    citeEvent(hit.id)
    return
  }
  if (hit.kind === 'chapter' || hit.kind === 'passage') {
    const labels = hit.kind === 'passage' && searchQ.value.trim() ? [searchQ.value.trim()] : []
    work.jumpTo(hit.chapterId || hit.id, labels, hit.offset)
  }
}

async function loadSnapshots() {
  if (!work.bundle) return
  const res = await api.get<{ items: typeof snapshots.value }>(`/api/v1/works/${work.bundle.id}/snapshots`)
  snapshots.value = res.items || []
}

async function createSnapshot() {
  if (!work.bundle || snapBusy.value) return
  snapBusy.value = true
  try {
    await api.post(`/api/v1/works/${work.bundle.id}/snapshots`, { label: snapLabel.value.trim() })
    snapLabel.value = ''
    await loadSnapshots()
    impact.value = '已创建作品保存点（各章正文快照）。'
  } finally {
    snapBusy.value = false
  }
}

async function restoreSnapshot(id: string) {
  if (!work.bundle) return
  const res = await api.post<{ restored: number; skipped: number; note: string }>(`/api/v1/snapshots/${id}/restore`)
  await work.load(workId())
  await loadVersions()
  await loadOverview()
  impact.value = `恢复保存点：改写 ${res.restored} 章，跳过 ${res.skipped} 章。${res.note || ''}`
}

async function loadOverview() {
  if (!work.bundle) return
  overview.value = await api.get(`/api/v1/works/${work.bundle.id}/overview`)
}

</script>

<template>
  <div v-if="err" class="library">{{ err }}</div>
  <div
    v-else-if="work.bundle"
    class="workbench"
    :class="{ 'is-resizing': !!paneDragging }"
    :style="workbenchStyle"
  >
    <aside class="pane">
      <div class="pane-h">作品</div>
      <div class="side-section">
        <RouterLink to="/">← 书库</RouterLink>
        <h3 style="margin: 8px 0 4px">{{ work.bundle.title }}</h3>
        <p class="hint">{{ setupSummary }}</p>
        <button class="ghost" type="button" style="margin: 4px 0 6px" @click="showSetup">定调</button>
        <RouterLink :to="`/w/${work.bundle.id}/review`">
          校对台<template v-if="work.bundle.reviewPending">（{{ work.bundle.reviewPending }} 个待处理）</template>
        </RouterLink>
      </div>
      <div class="pane-h">全书感</div>
      <div v-if="overview" class="side-section overview">
        <p class="hint">
          确认 {{ overview.confirmedChapters }} · 草稿 {{ overview.draftChapters }} · {{ overview.wordCount }} 字
        </p>
        <p class="hint">
          角色 {{ overview.charactersActive }}（钉死 {{ overview.charactersPinned }} / 待校对 {{ overview.charactersPending }}）
          · 关系 {{ overview.relations }} · 建议 {{ overview.proposals }}
        </p>
        <p class="hint">
          地点 {{ overview.locations }} · 事件 {{ overview.events }}
          · 线索开放 {{ overview.threadsOpen }}
          <template v-if="overview.threadsDue"> · 本章到期 {{ overview.threadsDue }}</template>
          <template v-if="overview.threadsOverdue"> · 逾期 {{ overview.threadsOverdue }}</template>
        </p>
        <div v-if="overview.debutOrder?.length" class="hint" style="margin-top: 6px">
          出场顺序：
          <span v-for="(d, i) in overview.debutOrder" :key="d.id">
            <template v-if="i"> → </template>第{{ d.idx }}章 {{ d.name }}
          </span>
        </div>
        <p v-for="(h, i) in overview.hints" :key="i" class="hint" :class="{ err: h.kind === 'warn' || h.kind === 'action' }" style="margin-top: 4px">
          {{ h.text }}
        </p>
        <button class="ghost" type="button" style="margin-top: 6px" @click="loadOverview">刷新仪表</button>
      </div>
      <div class="pane-h">搜索</div>
      <div class="side-section">
        <input v-model="searchQ" placeholder="角色 / 地点 / 正文…" @input="scheduleSearch" />
        <div v-for="hit in searchHits" :key="hit.kind + hit.id + (hit.offset || 0)" class="item" @click="openSearchHit(hit)">
          <span>{{ hit.label }}</span>
          <small>{{ hit.kind }}{{ hit.idx ? ' · 第' + hit.idx + '章' : '' }}</small>
        </div>
        <p v-if="searchQ.trim() && !searchHits.length" class="hint">无结果</p>
      </div>
      <div class="pane-h">作品保存点</div>
      <div class="side-section">
        <div class="form-row">
          <input v-model="snapLabel" placeholder="例如 v0.3 灯塔夜" />
          <button class="ghost" type="button" :disabled="snapBusy" @click="createSnapshot">存</button>
        </div>
        <div v-for="s in snapshots" :key="s.id" class="item">
          <span>{{ s.label }}</span>
          <small>
            {{ (s.createdAt || '').slice(0, 16) }}
            ·
            <a href="#" @click.prevent="restoreSnapshot(s.id)">恢复草稿章</a>
          </small>
        </div>
        <p v-if="!snapshots.length" class="hint">命名保存各章正文；确认稿须先重开再恢复。</p>
      </div>
      <div class="pane-h">导入</div>
      <div class="side-section">
        <textarea v-model="importText" class="import-box" placeholder="粘贴纯文本 / Markdown。识别「第X章」标题；没有标题则按长度切章。" />
        <input type="file" accept=".txt,.md,text/plain" @change="pickFile" />
        <label class="hint" style="display: flex; gap: 6px; align-items: flex-start; margin-top: 8px">
          <input v-model="copyrightAck" type="checkbox" />
          我确认导入内容的版权由自己负责，仅供个人拆解学习或改编。
        </label>
        <button type="button" style="margin-top: 8px" :disabled="importing" @click="runImport">切章导入</button>
        <button
          v-if="work.bundle.importJob && work.bundle.importJob.status !== 'done'"
          class="ghost"
          type="button"
          style="margin-top: 8px; margin-left: 8px"
          :disabled="importing"
          @click="continueImport"
        >
          继续导入（{{ work.bundle.importJob.doneParts }}/{{ work.bundle.importJob.totalParts }}）
        </button>
        <p v-if="importMsg" class="hint" style="margin-top: 8px">{{ importMsg }}</p>
      </div>
      <div class="pane-h">章</div>
      <div class="side-section">
        <div
          v-for="c in work.bundle.chapters"
          :key="c.id"
          class="item"
          :class="{ active: c.id === work.chapterId }"
          @click="selectChapter(c.id)"
        >
          <span>{{ c.title }}</span>
          <small>
            {{ c.status === 'confirmed' ? '确认' : '草稿' }}
            <template v-if="c.needsSplit"> · 待切</template>
            · <a href="#" @click.prevent.stop="citeChapter(c)">引用</a>
          </small>
        </div>
        <button class="ghost" type="button" style="margin-top: 8px" @click="addChapter">+ 新章</button>
      </div>
      <div v-if="work.bundle.locations?.length" class="pane-h">地点</div>
      <div v-if="work.bundle.locations?.length" class="side-section">
        <div v-for="p in work.bundle.locations" :key="p.id" class="item">
          <span>{{ p.name }}</span>
          <small>
            <a href="#" @click.prevent.stop="dropLocation(p.id)">上画布</a>
            ·
            <a href="#" @click.prevent.stop="citeLocation(p.id)">引用</a>
          </small>
        </div>
      </div>
      <div v-if="work.bundle.events?.length" class="pane-h">事件</div>
      <div v-if="work.bundle.events?.length" class="side-section">
        <div
          v-for="ev in work.bundle.events"
          :key="ev.id"
          class="item"
          @click="selectChapter(ev.chapterId, { openWrite: true })"
        >
          <span>第{{ ev.idx }}章事件<template v-if="ev.place"> · {{ ev.place }}</template></span>
          <small>
            <a href="#" @click.prevent.stop="dropEvent(ev.id)">上画布</a>
            ·
            <a href="#" @click.prevent.stop="citeEvent(ev.id)">引用</a>
          </small>
        </div>
      </div>
      <div class="pane-h">角色</div>
      <div class="side-section">
        <button type="button" @click="showCast">
          打开角色台（{{ castCount }} 人）
          <template v-if="pendingCast"> · {{ pendingCast }} 待校对</template>
        </button>
        <p class="hint" style="margin-top: 8px">添加、钉死、出场跳转改在中栏「角色」页，不必再往下滚左栏。</p>
      </div>
    </aside>

    <div
      class="pane-resizer pane-resizer-left"
      title="拖动调整左栏宽度"
      @pointerdown="startPaneDrag('left', $event)"
    />

    <main class="mid">
      <div class="mid-bar" style="overflow-x:auto;white-space:nowrap">
        <button class="tab" :class="{active:work.midView === 'storyCanvas'}" type="button" @click="showStory">故事画布</button>
        <button class="tab" :class="{ active: work.midView === 'setup' }" type="button" @click="showSetup">定调</button>
        <button class="tab" :class="{ active: work.midView === 'cast' || work.midView === 'canvas' }" type="button" @click="showCast">角色</button>
        <button class="tab" :class="{ active: work.midView === 'structure' }" type="button" @click="showStructure">章纲</button>
        <button class="tab" :class="{ active: work.midView === 'storyboard' }" type="button" @click="showStoryboard">故事板</button>
        <button class="tab" :class="{ active: work.midView === 'write' }" type="button" @click="showWrite">正文</button>
        <button class="tab" :class="{ active: work.midView === 'timeline' }" type="button" @click="showTimeline">时间线</button>
        <span v-if="work.midView==='storyCanvas'" class="hint">只读 · 选人看交集</span>
        <span class="hint" v-else-if="work.midView === 'canvas'">点角色聚光故事板 · 双击跳出场 · 空格/中键平移</span>
        <span class="hint" v-else-if="work.midView === 'setup'">类型 / 章数 / 总字数 → 每章建议字数 · Agent 默认挂钩</span>
        <span class="hint" v-else-if="work.midView === 'cast'">选章查看出场人物和关系变化</span>
        <span class="hint" v-else-if="work.midView === 'structure'">章纲 + 场景链 · 少字控多字 · 聚光同步高亮</span>
        <span class="hint" v-else-if="work.midView === 'storyboard'">左→右 = 正文序 · 点出场芯片聚光 · 与章纲共数据</span>
        <span class="hint" v-else-if="work.midView === 'timeline'">全书看章节 · 本章按原文顺序浏览</span>
        <span class="hint" v-else>{{ work.chapter?.title || '正文' }}{{ work.readMode ? ' · 阅读' : locked ? ' · 确认稿只读' : ' · 手改留在本章' }}</span>
        <div v-if="work.midView!=='storyCanvas' && work.bundle.chapters.length > 1" class="ch-switch" title="切换当前章（章纲 / 故事板 / 时间线跟着换）">
          <button
            v-for="c in work.bundle.chapters"
            :key="c.id"
            class="ghost ch-switch-btn"
            type="button"
            :class="{ active: c.id === work.chapterId }"
            @click="selectChapter(c.id)"
          >
            {{ c.idx }}
          </button>
        </div>
        <span style="flex: 1" />
        <button
          v-if="work.focusCastId"
          class="ghost spotlight-chip"
          type="button"
          title="查看含该角色的场景"
          @click="showStoryboard"
        >
          聚光 · {{ focusCastName }}
        </button>
        <button v-if="work.focusCastId" class="ghost" type="button" title="取消聚光" @click="work.setFocusCast('')">
          ×
        </button>
        <template v-if="work.midView === 'write'">
          <button
            class="ghost"
            type="button"
            :class="{ active: !work.readMode }"
            title="编辑正文"
            @click="setReadMode(false)"
          >
            编辑
          </button>
          <button
            class="ghost"
            type="button"
            :class="{ active: work.readMode }"
            title="Kindle 幅面翻页阅读"
            @click="setReadMode(true)"
          >
            阅读
          </button>
          <span v-if="locked" class="badge">已确认</span>
          <button
            v-if="!locked && work.chapter"
            type="button"
            :disabled="agent.running"
            title="按章纲与场景链起草正文草稿（待采纳）"
            @click="draftCurrentChapter"
          >
            {{ agent.running ? '起草中…' : '起草' }}
          </button>
          <button v-if="!locked" class="ghost" type="button" @click="confirmChapter">本章确认</button>
          <button v-else class="ghost" type="button" @click="reopenChapter">重开修改</button>
          <button class="ghost" type="button" @click="toggleDiff">{{ showDiff ? '关对比' : '版本对比' }}</button>
          <select v-if="versions.length && !locked" v-model="restoreId" style="max-width: 200px">
            <option v-for="v in versions" :key="v.id" :value="v.id">{{ v.source }} · {{ (v.createdAt || '').slice(0, 16) }}</option>
          </select>
          <button v-if="versions.length && !locked" class="ghost" type="button" @click="restoreVersion">回滚此版本</button>
        </template>
      </div>
      <div class="mid-body">
      <WorkSetup v-show="work.midView === 'setup'" />
      <StoryCanvas ref="storyRef" :key="'story-'+work.bundle.id" v-show="work.midView==='storyCanvas'" :dirty="dirtyChapter" @read="readStory" @create="addChapter" @import="importStory" @timeline="(id,event)=>timelineRef?.fromStory(id,event)" />
      <CharacterDesk ref="deskRef"
        v-show="work.midView === 'cast' || work.midView === 'canvas'"
        :key="work.bundle.id"
        @drop="dropToCanvas"
        @jump="(ch, chapterId) => jumpChar(ch, chapterId)"
        @chapter="id => selectChapter(id, { openWrite: true })"
        @new-page="addPage"
        @changed="loadOverview"
      >
        <RelationCanvas
          :key="work.page?.id || 'page'"
          ref="canvas"
          @jump="(id) => { const ch = work.characters.find((x) => x.id === id); if (ch) jumpChar(ch) }"
        />
      </CharacterDesk>
      <ChapterStructure v-show="work.midView === 'structure'" />
      <SceneStoryboard v-show="work.midView === 'storyboard'" />
      <Timeline ref="timelineRef" :dirty="dirtyChapter" @read="readTimeline" @changed="loadOverview"
        v-show="work.midView === 'timeline'"
        @jump="(cid, chapterId) => { const ch = work.characters.find((x) => x.id === cid); if (ch) jumpChar(ch, chapterId) }"
        @open-chapter="(chapterId) => selectChapter(chapterId, { openWrite: true })"
      />
      <section v-show="work.midView === 'write'" class="editor">
        <p v-if="impact" class="hint" style="padding: 0 18px">{{ impact }}</p>
        <div v-if="showDiff" class="diff">
          <div v-for="(s, i) in spans" :key="i" :class="'diff-' + s.kind">{{ s.text || ' ' }}</div>
          <p v-if="!spans.length" class="hint">还没有可对比的确认版本。</p>
        </div>
        <ReadMode
          v-else-if="work.chapter && work.readMode"
          :key="'read-' + work.chapter.id"
          :body="work.chapter.body"
          :chapter-id="work.chapter.id"
          :highlight-offset="work.highlightOffset"
          :cursor-rune="work.cursorRune"
          @cursor="work.setCursorRune"
        />
        <div v-else-if="work.chapter" class="write-with-rail">
          <div class="write-main">
            <button v-if="fromStory" class="ghost appear-chip" @click="showStory">← 返回故事画布</button>
            <button v-if="returnTimeline === work.chapter.id" class="ghost appear-chip"
              @click="showTimeline">← 返回时间线</button>
            <ChapterBody
              :key="work.chapter.id"
              ref="bodyRef"
              :body="work.chapter.body"
              :locked="locked"
              :labels="work.highlightLabels"
              :scroll-offset="work.highlightOffset"
              @update:body="onBodyEdit"
              @cite="citePassage"
              :dirty="dirtyBody"
              @event="createSelectionEvent"
              @viewport="onBodyViewport"
              @cursor="work.setCursorRune"
            />
            <p v-if="work.highlightLabels.length || work.highlightOffset != null" class="hint" style="padding: 6px 18px">
              已跳到「{{ work.highlightLabels[0] || '出场位置' }}」{{ work.highlightOffset != null ? '索引位置' : '首次出场' }}。点章列表可退出高亮并编辑。
            </p>
          </div>
          <BodyRail
            v-model:collapsed="railCollapsed"
            :nodes="railNodes"
            :active-id="railActiveId"
            @jump="jumpRail" @timeline="expandTimeline"
          />
        </div>
        <BodyStats
          v-if="work.chapter"
          :chapter-body="work.chapter.body"
          :book-bodies="work.bundle.chapters.map((c) => c.body)"
          :chapter-title="work.chapter.title"
        />
      </section>
      </div>
    </main>

    <div
      class="pane-resizer pane-resizer-right"
      title="拖动调整 Agent 栏宽度"
      @pointerdown="startPaneDrag('right', $event)"
    />

    <AgentPane />
  </div>
  <div v-else class="library hint">载入作品…</div>
</template>
