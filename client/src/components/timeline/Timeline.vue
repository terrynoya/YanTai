<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch, watchEffect } from 'vue'
import { api, type StoryThread } from '../../api'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type Beat = { chapterId: string; count: number; facts: string[] | null }
type Lane = { characterId: string; name: string; beats: Beat[] }
import TimelineReader from './TimelineReader.vue'
import CharacterTrail from './CharacterTrail.vue'
import ThreadBoard from './ThreadBoard.vue'
import PlanMove from './PlanMove.vue'
import EventEditor from './EventEditor.vue'
import { derived, lineOf, plan, storyColumns, timeLabel, type TimelineEvent, type Evidence } from './story'
type Col = {
  id: string
  idx: number
  title: string
  status: string
  summary: string
  place?: string
  events: TimelineEvent[] | null
}
type Place = { id: string; name: string; chapters: number[] | null }

type Proposal = { id: string; kind: string; status: string; text: string; chapter: number }

const agent = useAgentStore()
const proposals = ref<Proposal[]>([])
const busy = ref('')
const props = defineProps<{ dirty: (id: string) => boolean }>()
const reader = ref<InstanceType<typeof TimelineReader>>()
const browsing = ref('')
const reading = ref<{ id: string; offset: number; eventId?: string }>()
const modes = { outline: '更多视图', cards: '横向卡片', lanes: '泳道对照', people: '人物', threads: '伏笔', matrix: '矩阵' }
const mode = ref<keyof typeof modes>('outline')
const matrix = computed(() => mode.value === 'matrix')
const dual = computed(() => mode.value === 'outline' || mode.value === 'lanes' || mode.value === 'cards' || mode.value === 'people')
const subview = ref<{ focusCurrent: () => void }>()
const undo = ref<{ id: string; label: string }>()
const moving = ref<{ event: TimelineEvent; chapterId?: string; ord?: number; target?: TimelineEvent }>()
const dragging = ref('')
const over = ref('')
const axis = ref('chapter')
const storyMode = computed(() => mode.value === 'lanes' || (dual.value && axis.value === 'story' && !(mode.value === 'outline' && browsing.value)))
const revision = ref('')
const editor = ref<{ event?: TimelineEvent; chapterId: string; evidence?: Evidence }>()
const selected = ref('')
const linesFilter = ref<string[]>([])
const source = ref('')
const restore = ref<(() => void) | null>(null)
const work = useWorkStore()
const citations = useCitationStore()
const emit = defineEmits<{
  changed: []
  jump: [characterId: string, chapterId: string]
  openChapter: [chapterId: string]
  read: [id: string, start?: number, quote?: string, resume?: boolean]
}>()
const lanes = ref<Lane[]>([])
const cols = ref<Col[]>([])
const places = ref<Place[]>([])
const threads = ref<StoryThread[]>([])
const proposalCount = ref(0)
const err = ref('')
const threadTitle = ref('')
const threadDue = ref(0)

const query = ref('')
const person = ref<string[]>([])
const place = ref<string[]>([])
const full = ref(false)
const scroll = ref<HTMLElement>()
const loading = ref(false)
let request = 0

async function load() {
  if (!work.bundle) return
  const seq = ++request
  loading.value = true
  err.value = ''
  try {
    const res = await api.get<{
      undo?: { id: string; label: string }
      revision: string
      lanes: Lane[]
      chapters: Col[]
      proposals?: Proposal[]
      proposalCount: number
      places: Place[]
      threads: StoryThread[]
    }>(`/api/v1/works/${work.bundle.id}/timeline`)
    if (seq !== request) return
    undo.value = res.undo
    revision.value = res.revision
    lanes.value = res.lanes || []
    cols.value = res.chapters || []
    places.value = res.places || []
    threads.value = res.threads || []
    proposals.value = res.proposals || []
    proposalCount.value = res.proposalCount || 0
  } catch (e: any) {
    if (seq === request) {
      err.value = '事件加载失败 · ' + (e.message || String(e))
      revision.value = ''
    }
  } finally {
    if (seq === request) loading.value = false
  }
}

async function addThread() {
  if (!work.bundle || !threadTitle.value.trim()) return
  busy.value = 'thread'
  try {
    await api.post(`/api/v1/works/${work.bundle.id}/threads`, {
      title: threadTitle.value.trim(),
      plantedChapter: work.chapter?.idx || 1,
      dueChapter: threadDue.value,
    })
    threadTitle.value = ''
    await load()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    busy.value = ''
  }
}

async function resolveThread(id: string) {
  busy.value = id
  try {
    await api.post(`/api/v1/threads/${id}/resolve`, {
      chapterId: work.chapter?.id,
      version: threads.value.find((t) => t.id === id)?.version,
    })
    await load()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    busy.value = ''
  }
}

async function deferThread(id: string) {
  busy.value = id
  try {
    await api.post(`/api/v1/threads/${id}/defer`, { by: 1 })
    await load()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    busy.value = ''
  }
}

async function acceptProposal(id: string) {
  busy.value = id
  try {
    await api.post(`/api/v1/proposals/${id}/accept`)
    agent.bumpContent()
    if (work.bundle) await work.load(work.bundle.id)
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    busy.value = ''
  }
}

async function rejectProposal(id: string) {
  busy.value = id
  try {
    await api.post(`/api/v1/proposals/${id}/reject`)
    await load()
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    busy.value = ''
  }
}

function threadTone(th: StoryThread) {
  const idx = work.chapter?.idx || 0
  if (th.dueChapter > 0 && th.dueChapter < idx) return 'overdue'
  if (th.dueChapter > 0 && th.dueChapter === idx) return 'due'
  return ''
}

function citePlace(p: Place) {
  citations.upsert({ id: `loc:${p.id}`, kind: 'location', label: `地点·${p.name}` })
}

function openPlaceInChapter(p: Place, c: Col) {
  citePlace(p)
  emit('openChapter', c.id)
}

function citeEvent(ev: TimelineEvent) {
  citations.upsert({
    id: `event:${ev.id}`,
    kind: 'event',
    preview: ev.summary,
    label: plan(ev) ? `计划·${ev.title}` : `事件·${ev.title}`,
  })
}

function openEvent(ev: TimelineEvent) {
  citeEvent(ev)
  if (ev.chapterId) emit('openChapter', ev.chapterId)
}

function openChapter(c: Col) {
  emit('openChapter', c.id)
}

const hasDraftBody = computed(() =>
  (work.bundle?.chapters || []).some((c) => c.status !== 'confirmed' && !!(c.body || '').trim()),
)
const hasConfirmed = computed(() => cols.value.some((c) => c.status === 'confirmed'))

function beatOf(lane: Lane, chapterId: string) {
  return lane.beats.find((b) => b.chapterId === chapterId)
}

const names = computed(
  () => new Map(work.characters.filter((c) => c.status !== 'ignored').map((c) => [c.id, c.name])),
)
const chapters = computed(() => {
  const data: Col[] = cols.value.length ? cols.value : (work.bundle?.chapters || []).map(c => ({
    id: c.id, idx:c.idx, title:c.title, summary:c.summary || '', status:c.status, events:[]
  }))
  const items = data.map((c) => ({
    ...c,
    events: (c.events || []).map((e) => ({
      ...e,
      idx: c.idx,
      actors: (e.actorIds || []).map((id) => names.value.get(id)).filter(Boolean),
    })),
    people: [] as (Beat & { id: string; name: string })[],
    locations: places.value.filter(
      (p) => p.chapters?.includes(c.idx) || c.events?.some((e) => e.locationId === p.id),
    ),
  }))
  const byId = new Map(items.map((c) => [c.id, c]))
  for (const lane of lanes.value) {
    for (const beat of lane.beats) {
      byId.get(beat.chapterId)?.people.push({ ...beat, id: lane.characterId, name: lane.name })
    }
  }
  return items
})
const events = computed(() => chapters.value.flatMap((c) => c.events))
const eventById = computed(() => new Map(events.value.map((e) => [e.id, e])))
function when(e: TimelineEvent) {
  const t = e.story.time
  const anchor = eventById.value.get(t.anchor)
  if (!anchor) return timeLabel(e)
  const relation =
    t.mode === 'same'
      ? '同时'
      : t.mode === 'before'
        ? '之前'
        : t.mode === 'after'
          ? '之后'
          : (t.delta < 0 ? '前' : '后') + Math.abs(t.delta / 1440) + ' 天'
  return (e.timing.start == null ? '待定位' : timeLabel(e)) + ' ·「' + anchor.title + '」' + relation
}
const lines = computed(() => [
  ...new Set(['主线', ...events.value.flatMap((e) => [lineOf(e), ...(e.story.cross || [])])]),
])
const placeNames = computed(() => [
  ...new Set([...places.value.map((p) => p.name), ...events.value.map((e) => e.place).filter(Boolean)]),
])
function inLine(e: TimelineEvent, l: string) {
  return lineOf(e) === l || !!e.story.cross?.includes(l)
}
function bySource(e: TimelineEvent) {
  return !source.value || (source.value === 'plan' ? plan(e) : !plan(e))
}
function matches(e: TimelineEvent) {
  return (
    bySource(e) &&
    (!linesFilter.value.length || linesFilter.value.some((l) => inLine(e, l))) &&
    (!person.value.length ||
      [...(e.actorIds || []), ...(e.story.mentions || [])].some((id) => person.value.includes(id))) &&
    (!place.value.length || place.value.includes(e.place)) &&
    [
      e.title,
      e.summary,
      e.place,
      when(e),
      lineOf(e),
      ...(e.story.cross || []),
      e.story.cause,
      e.story.result,
      '第' + e.idx + '章',
      ...(e.actorIds || []).map((id) => names.value.get(id)),
    ]
      .join(' ')
      .toLowerCase()
      .includes(query.value.trim().toLowerCase())
  )
}
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return chapters.value
    .map((c) => ({ ...c, events: c.events.filter(bySource) }))
    .filter((c) => {
      if (source.value && !c.events.length) return false
      if (linesFilter.value.length && !c.events.some((e) => linesFilter.value.some((l) => inLine(e, l))))
        return false
      if (
        person.value.length &&
        !c.people.some((p) => person.value.includes(p.id)) &&
        !c.events.some((e) =>
          [...(e.actorIds || []), ...(e.story.mentions || [])].some((id) => person.value.includes(id)),
        )
      )
        return false
      if (
        place.value.length &&
        !c.locations.some((p) => place.value.includes(p.name)) &&
        !c.events.some((e) => place.value.includes(e.place))
      )
        return false
      return (
        !term ||
        [
          `第${c.idx}章`,
          c.title,
          c.summary,
          ...c.locations.map((p) => p.name),
          ...c.people.flatMap((p) => [p.name, ...(p.facts || [])]),
        ]
          .join(' ')
          .toLowerCase()
          .includes(term) ||
        c.events.some(matches)
      )
    })
})
const ordered = computed(() => events.value.filter(matches))
const columns = computed(() => storyColumns(ordered.value))
const activeLines = computed(() =>
  lines.value.filter(
    (l) => (!linesFilter.value.length || linesFilter.value.includes(l)) && ordered.value.some((e) => inLine(e, l)),
  ),
)
const filtered = computed(
  () => !!(query.value || source.value || person.value.length || place.value.length || linesFilter.value.length),
)
const eventRows = computed(() => visible.value.flatMap((c) => c.events))
const cited = computed(() => new Set(citations.items.map((item) => item.id)))
const openThreads = computed(() => threads.value.filter((t) => t.status !== 'resolved'))

function toggleFilter(list: string[], key: string) {
  const index = list.indexOf(key)
  if (index < 0) list.push(key)
  else list.splice(index, 1)
  if (scroll.value) scroll.value.scrollLeft = 0
}
function resetFilters() {
  query.value = source.value = ''
  person.value = []
  place.value = []
  linesFilter.value = []
  restore.value = null
}
async function locate(focus = selected.value) {
  await nextTick()
  const el = scroll.value
  if (!el) return
  const target =
    (focus && el.querySelector<HTMLElement>('[data-event="' + CSS.escape(focus) + '"]')) ||
    el.querySelector<HTMLElement>('.current')
  if (!target) {
    el.scrollLeft = 0
    return
  }
  const box = target.getBoundingClientRect()
  const container = el.getBoundingClientRect()
  el.scrollLeft += box.left - container.left - (el.clientWidth - box.width) / 2
  if (storyMode.value || focus) el.scrollTop += box.top - container.top - (storyMode.value ? 82 : 142)
}
async function undoLast() {
  if (
    !work.bundle ||
    !undo.value ||
    busy.value ||
    !window.confirm('确认撤销「' + undo.value.label + '」？正文不变。')
  )
    return
  busy.value = 'undo'
  try {
    const res = await api.post<{ eventId: string }>(
      `/api/v1/works/${work.bundle.id}/timeline/changes/${undo.value.id}/undo`,
      {
        requestId: Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-'),
        baseRevision: revision.value,
      },
    )
    await saved(res.eventId || '')
  } catch (e: any) {
    err.value = e.message
  } finally {
    busy.value = ''
  }
}
function startDrag(ev: DragEvent, e: TimelineEvent) {
  if (e.source !== 'planned' || !ev.dataTransfer) {
    ev.preventDefault()
    return
  }
  dragging.value = e.id
  ev.dataTransfer.effectAllowed = 'move'
  ev.dataTransfer.setData('text/plain', e.id)
}
function hover(ev: DragEvent, key: string) {
  if (!dragging.value) return
  ev.preventDefault()
  over.value = key
  const box = scroll.value?.getBoundingClientRect()
  if (box && scroll.value)
    scroll.value.scrollLeft += ev.clientX > box.right - 48 ? 24 : ev.clientX < box.left + 48 ? -24 : 0
}
function drop(dest: { chapterId?: string; ord?: number; target?: TimelineEvent }) {
  const event = eventById.value.get(dragging.value)
  dragging.value = over.value = ''
  if (event?.source === 'planned') moving.value = { event, ...dest }
}
async function refreshThreads() {
  await load()
  emit('changed')
}
function goCurrent() {
  if (mode.value === 'outline' && browsing.value && work.chapter && browsing.value !== work.chapter.id) {
    enter(work.chapter.id)
    return
  }
  const current = work.chapter?.id
  const here = storyMode.value
    ? ordered.value.some((e) => e.chapterId === current)
    : visible.value.some((c) => c.id === current)
  if ((!here || (mode.value === 'outline' && browsing.value && !ordered.value.some(e => e.chapterId === current && !derived(e)))) && filtered.value) {
    const prev = [query.value, source.value] as const
    const filters = [person.value, place.value, linesFilter.value] as const
    resetFilters()
    restore.value = () => {
      query.value = prev[0]
      source.value = prev[1]
      person.value = filters[0]
      place.value = filters[1]
      linesFilter.value = filters[2]
      restore.value = null
    }
  }
  if (mode.value === 'outline') {
    void nextTick(() => reader.value?.locate(current || ''))
    return
  }
  if (subview.value) {
    void nextTick(() => subview.value?.focusCurrent())
    return
  }
  if (scroll.value) scroll.value.scrollTop = 0
  const target = events.value.find((e) => e.id === selected.value && e.chapterId === current)
  if (!target && storyMode.value && !ordered.value.some((e) => e.chapterId === current)) axis.value = 'chapter'
  void locate(target?.id || '')
}
function edit(e: TimelineEvent) {
  selected.value = e.id
  editor.value = { event: e, chapterId: e.chapterId }
}
async function fromSelection(chapterId: string, evidence: Evidence) {
  revision.value = ''
  if (browsing.value && browsing.value !== chapterId) enter(chapterId)
  work.midView = 'timeline'
  await nextTick()
  editor.value = { chapterId, evidence }
}
function filters() {
  return { query: query.value, source: source.value, person: person.value, place: place.value, lines: linesFilter.value }
}
let bookFilters: ReturnType<typeof filters> | undefined
function enter(id: string, eventId = '') {
  if (!id) return
  const same = id === browsing.value
  if (!browsing.value) bookFilters = filters()
  resetFilters()
  mode.value = 'outline'
  browsing.value = id
  selected.value = eventId
  if (same) void nextTick(() => reader.value?.locate(id, eventId, !!reading.value))
}
function book() {
  mode.value = 'outline'
  browsing.value = ''
  reading.value = undefined
  if (bookFilters) {
    query.value = bookFilters.query
    source.value = bookFilters.source
    person.value = bookFilters.person
    place.value = bookFilters.place
    linesFilter.value = bookFilters.lines
    bookFilters = undefined
  }
}
function fromRail(id: string, offset: number, eventId?: string) {
  reading.value = { id, offset, eventId }
  work.midView = 'timeline'
  enter(id, eventId)
}
watch(reading, (entry, _, onCleanup) => {
  if (!entry) return
  onCleanup(watch(() => work.bundle?.chapters.find(c => c.id === entry.id)?.body, () => {
    reading.value = undefined
  }))
})
function switchView(next: keyof typeof modes) {
  mode.value = next
  if (next === 'lanes') axis.value = 'story'
  if (next === 'cards') axis.value = 'chapter'
}
function fromStory(id: string, eventId?: string) {
  reading.value = undefined
  work.midView = 'timeline'
  enter(id, eventId)
}
defineExpose({ fromSelection, fromRail, fromStory, selectedEvent: () => eventById.value.get(selected.value) })
async function saved(id: string) {
  const removed = selected.value
  editor.value = undefined
  moving.value = undefined
  selected.value = id
  emit('changed')
  await load()
  if (work.bundle && !err.value) {
    work.bundle.events = events.value.map((e) => ({ ...e }))
    if (!eventById.value.has(id || removed)) {
      citations.remove('event:' + (id || removed))
      selected.value = ''
    }
    const current = eventById.value.get(id)
    if (current && cited.value.has('event:' + id)) citeEvent(current)
  }
  if (id && !ordered.value.some((e) => e.id === id)) resetFilters()
  if (reader.value && id) reader.value.locate(eventById.value.get(id)?.chapterId || '', id)
  else void locate()
}
function jumpEvidence(id: string, evidence?: Evidence) {
  editor.value = undefined
  emit('read', id, evidence?.start, evidence?.quote)
}
function escape(e: KeyboardEvent) {
  if (!editor.value && !moving.value && e.key === 'Escape') full.value = false
}
watch([mode, axis], () => {
  void locate()
})
watch(full, (enabled) => {
  if (enabled) window.addEventListener('keydown', escape)
  else window.removeEventListener('keydown', escape)
  void locate()
})
watchEffect(() => {
  work.timelineView = work.midView === 'timeline' ? {
    mode: mode.value,
    axis: axis.value,
    chapterId: mode.value === 'outline' ? browsing.value || undefined : undefined,
    eventId: mode.value !== 'threads' ? selected.value || undefined : undefined,
  } : undefined
})
onUnmounted(() => { work.timelineView = undefined })
onUnmounted(() => window.removeEventListener('keydown', escape))
watch(
  () => work.bundle?.id,
  () => {
    request++
    moving.value = undefined
    undo.value = undefined
    bookFilters = undefined
    book()
    editor.value = undefined
    selected.value = ''
    revision.value = ''
    cols.value = []
    lanes.value = []
    places.value = []
    threads.value = []
    proposals.value = []
    proposalCount.value = 0
    threadTitle.value = ''
    resetFilters()
  },
)
watch(
  () => work.chapter?.idx,
  (idx) => {
    threadDue.value = (idx || 1) + 1
  },
  { immediate: true },
)
watch(
  [() => work.midView, () => work.bundle, () => work.chapter?.status],
  async () => {
    if (work.midView !== 'timeline') {
      editor.value = undefined
      moving.value = undefined
      full.value = false
      return
    }
    const first = !cols.value.length
    await load()
    if (work.midView !== 'timeline') return
    if (mode.value === 'outline') {
      if (first && !browsing.value && !filtered.value && !selected.value)
        void nextTick(() => reader.value?.locate(work.chapter?.id || ''))
      return
    }
    if (selected.value) void locate()
    else goCurrent()
  },
  { immediate: true },
)
watch(
  () => work.chapter?.id,
  () => {
    if (work.midView === 'timeline') goCurrent()
  },
)
watch([query, person, place, linesFilter, source], () => {
  if (scroll.value) scroll.value.scrollLeft = 0
})
</script>

<template>
  <div class="timeline" :class="{ full }">
    <div class="tools">
      <strong>剧情时间线</strong>
      <button :aria-pressed="!browsing && mode === 'outline'" :class="{ ghost: !!browsing || mode !== 'outline' }" @click="book">全书</button>
      <button :aria-pressed="!!browsing && mode === 'outline'" :class="{ ghost: !browsing || mode !== 'outline' }" :disabled="!work.chapter"
        @click="work.chapter && enter(work.chapter.id, eventById.get(selected)?.chapterId === work.chapter.id ? selected : '')">本章</button>
      <select aria-label="更多视图" :value="mode" @change="switchView(($event.target as HTMLSelectElement).value as keyof typeof modes)">
        <option v-for="(label,key) in modes" :key="key" :value="key">{{ label }}</option>
      </select>
      <select v-if="dual && mode !== 'lanes' && !(browsing && mode === 'outline')" v-model="axis" aria-label="排列顺序">
        <option value="chapter">章节顺序</option>
        <option value="story">故事时间</option>
      </select>
      <span class="hint">{{ mode === 'outline' && browsing ? '正文顺序' : visible.length + ' / ' + chapters.length + ' 章' }}</span>
      <button
        v-if="undo"
        class="ghost"
        :title="'撤销 ' + undo.label"
        :disabled="!!busy || loading"
        @click="undoLast"
      >
        ↶ 撤销
      </button>
      <button :disabled="loading || !work.chapter || !revision" @click="editor = { chapterId: (mode === 'outline' && browsing) || work.chapter!.id }">
        ＋ 事件
      </button>
      <button class="ghost" :disabled="!cols.length" @click="goCurrent">定位当前章</button>
      <button class="ghost" :aria-pressed="full" @click="full = !full">{{ full ? '退出全屏' : '全屏' }}</button>
    </div>
    <div class="filters">
      <input v-model="query" type="search" aria-label="搜索章节" placeholder="搜章节、事件或人物状态" />
      <details
        v-for="filter in [
          { title: '人物', selected: person, options: [...names] },
          { title: '地点', selected: place, options: placeNames.map((l) => [l, l]) },
          { title: '剧情线', selected: linesFilter, options: lines.map((l) => [l, l]) },
        ]"
        :key="filter.title"
        class="picker"
      >
        <summary>{{ filter.title }} {{ filter.selected.length || '⌄' }}</summary>
        <div>
          <label v-for="[key, label] in filter.options" :key="key">
            <input
              type="checkbox"
              :checked="filter.selected.includes(key!)"
              @change="toggleFilter(filter.selected, key!)"
            />
            {{ label }}
          </label>
          <small v-if="!filter.options.length">暂无记录</small>
          <button class="ghost" @click="($event.currentTarget as HTMLElement).closest('details')!.open = false">
            完成
          </button>
        </div>
      </details>
      <select v-model="source" aria-label="来源">
        <option value="">全部来源</option>
        <option value="actual">隐藏计划</option>
        <option value="plan">仅计划</option>
      </select>
      <button v-if="restore" class="ghost" @click="restore()">恢复筛选</button>
      <button v-if="filtered" class="ghost" @click="resetFilters">重置</button>
    </div>
    <details v-if="mode !== 'threads'" class="threads">
      <summary>
        未收线索 {{ openThreads.length }} · {{ openThreads.filter((t) => threadTone(t)).length }} 条到期或逾期
        <span v-if="proposalCount">　待采用建议 {{ proposalCount }} 条</span>
      </summary>
      <div v-if="proposals.length" class="proposal-list">
        <div class="hint">待采用建议（{{ proposalCount }}）</div>
        <div class="timeline-side-scroll">
          <div v-for="p in proposals" :key="p.id" class="item proposal-item">
            <span>
              <template v-if="p.chapter">第{{ p.chapter }}章 · </template>{{ p.text }}
            </span>
            <button
              class="ghost appear-chip"
              type="button"
              :disabled="busy === p.id"
              @click="acceptProposal(p.id)"
            >
              采用
            </button>
            <button
              class="ghost appear-chip"
              type="button"
              :disabled="busy === p.id"
              @click="rejectProposal(p.id)"
            >
              忽略
            </button>
          </div>
        </div>
      </div>
      <div v-for="th in openThreads" :key="th.id" class="item" :class="threadTone(th)">
        <span
          >{{ th.title }} · 第{{ th.plantedChapter }}章种下
          <template v-if="th.dueChapter"> · 第{{ th.dueChapter }}章到期</template>
          {{ threadTone(th) === 'overdue' ? ' · 已逾期' : threadTone(th) ? ' · 本章到期' : '' }}
        </span>
        <button class="ghost" :disabled="!!busy" @click="deferThread(th.id)">延后一章</button>
        <button class="ghost" :disabled="!!busy" @click="resolveThread(th.id)">收回</button>
      </div>
      <form v-if="work.chapter" class="filters" @submit.prevent="addThread">
        <input v-model="threadTitle" :placeholder="`第${work.chapter.idx}章新线索`" required />
        <label>到期章 <input v-model.number="threadDue" type="number" min="1" required /></label>
        <button :disabled="!!busy">记下</button>
      </form>
    </details>
    <p v-if="err" class="err">{{ err }} <button @click="load">重试</button></p>
    <span v-if="mode === 'outline' && loading && !cols.length" class="hint">正在加载事件…</span>
    <TimelineReader v-if="mode === 'outline'" ref="reader" :key="work.bundle?.id"
      :chapters="chapters" :visible="visible" :filtered="filtered" :matches="matches"
      :chapter-id="browsing" :story="storyMode" :dirty="props.dirty" :names="names" :threads="threads"
      :when="when" :selected="selected" :reading="reading" :ready="!!revision && !loading"
      @select="selected = $event" @enter="enter" @book="book" @clear="resetFilters"
      @open="(id,start,quote,resume) => emit('read', id,start,quote,resume)"
      @storyboard="id => { work.chapterId = id; work.midView = 'storyboard' }"
      @edit="edit" @cite="citeEvent" @add="id => editor = { chapterId:id }"
      @move="event => moving = { event }" @threads="switchView('threads')" />
    <p v-else-if="loading && !cols.length">正在加载时间线…</p>
    <p v-else-if="!cols.length">还没有章节。先写或导入一章。</p>
    <CharacterTrail
      v-else-if="mode === 'people'"
      ref="subview"
      :events="browsing ? ordered.filter(e => e.chapterId === browsing) : ordered"
      :all="events"
      :story-axis="storyMode"
      :revision="revision"
      :initial="person[0] || ''"
      :selected="selected"
      @focus="selected = $event"
      @edit="edit"
    />
    <ThreadBoard
      v-else-if="mode === 'threads'"
      ref="subview"
      :threads="threads"
      :events="events"
      :chapters="visible"
      @edit="edit"
      @open="emit('openChapter', $event)"
      @reset="resetFilters"
      @reload="refreshThreads"
    />
    <p v-else-if="storyMode && !ordered.length">
      暂无匹配事件。<button v-if="filtered" class="ghost" @click="resetFilters">清空筛选</button>
    </p>
    <div
      v-else-if="storyMode"
      ref="scroll"
      class="story-grid"
      tabindex="0"
      :style="{ gridTemplateColumns: '96px repeat(' + columns.length + ', 254px)' }"
    >
      <div class="corner">剧情线</div>
      <div v-for="col in columns" :key="col.key" class="tick">
        {{ col.title }}
        <small
          >{{ col.events.length }} 项{{
            col.events.length > 1 && col.key !== 'pending' ? ' · 时间重叠' : ''
          }}</small
        >
      </div>
      <template v-for="l in activeLines" :key="l">
        <div class="lane">{{ l }}</div>
        <div
          v-for="col in columns"
          :key="col.key"
          class="slot"
          :class="{ dropzone: over === col.key }"
          @dragover="hover($event, col.key)"
          @drop.prevent="drop({ target: col.events[0] })"
        >
          <section
            :draggable="e.source === 'planned'"
            @dragstart="startDrag($event, e)"
            @dragend="dragging = over = ''"
            @click.self="edit(e)"
            v-for="e in col.events.filter((x) => inLine(x, l))"
            :key="e.id"
            :data-event="e.id"
            :class="{ plan: plan(e), current: e.chapterId === work.chapter?.id, chosen: selected === e.id }"
          >
            <div class="event-head">
              <b>第{{ e.idx }}章 · {{ plan(e) ? '计划' : derived(e) ? '整章概述' : '事件' }}</b>
              <button class="ghost" @click="citeEvent(e)">
                {{ cited.has('event:' + e.id) ? '已引用' : '＋ 引用' }}
              </button>
            </div>
            <button
              v-if="e.source === 'planned'"
              class="ghost move"
              title="拖到目标列，或点此选择位置"
              @click="moving = { event: e }"
            >
              ⠿ 移动
            </button>
            <button class="card-title" @click="edit(e)">
              {{ lineOf(e) !== l ? '交汇 · ' : '' }}{{ e.title || '未命名事件' }}
            </button>
            <small>{{ when(e) }} {{ e.evidenceState === 'stale' ? '· 待重绑' : '' }}</small>
            <p @click="edit(e)">{{ e.summary }}</p>
            <div class="context">
              {{ derived(e) && e.actors.length ? '本章出场 · ' : ''
              }}{{ [...e.actors, e.place].filter(Boolean).join(' · ') }}
            </div>
            <button class="ghost" @click="emit('openChapter', e.chapterId)">打开第{{ e.idx }}章 ↗</button>
          </section>
        </div>
      </template>
    </div>
    <p v-else-if="!visible.length">
      没有匹配的章节。<button class="ghost" @click="resetFilters">清空筛选</button>
    </p>
    <div v-else-if="matrix" ref="scroll" class="timeline-scroll">
      <table class="timeline-table">
        <thead>
          <tr>
            <th class="lane-name">泳道</th>
            <th v-for="c in visible" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                class="chapter-head"
                :class="{ current: c.id === work.chapterId }"
                type="button"
                :title="'查看本章；点「打开」进正文'"
                @click="work.chapterId = c.id"
              >
                <div class="chapter-head-main">
                  第{{ c.idx }}章<template v-if="c.id === work.chapterId"> · 当前</template>
                </div>
                <small>{{ c.status === 'confirmed' ? '确认' : '草稿' }} · {{ c.title || '未命名' }}</small>
              </button>
              <button class="ghost appear-chip" type="button" style="margin-top: 4px" @click="openChapter(c)">
                打开正文
              </button>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="visible.length + 1">人</th>
          </tr>
          <tr v-if="!lanes.length">
            <th class="lane-name">—</th>
            <td :colspan="visible.length" class="hint">
              <template v-if="hasDraftBody">有正文时会扫描出场；若仍为空，检查角色名是否写进正文。</template>
              <template v-else>写正文或导入后，出场会按章显示在这里。</template>
            </td>
          </tr>
          <tr v-for="lane in lanes" :key="lane.characterId">
            <th class="lane-name">{{ lane.name }}</th>
            <td v-for="c in visible" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                v-if="beatOf(lane, c.id)"
                class="beat"
                type="button"
                :title="(beatOf(lane, c.id)?.facts || []).join('；') || '跳到正文出场'"
                @click="emit('jump', lane.characterId, c.id)"
              >
                ×{{ beatOf(lane, c.id)?.count }}
              </button>
            </td>
          </tr>

          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="visible.length + 1">地</th>
          </tr>
          <tr v-if="!places.length">
            <th class="lane-name">—</th>
            <td :colspan="visible.length" class="hint">
              <template v-if="hasConfirmed">已确认章若仍无地点，可能被噪声过滤或正文未出现地名。</template>
              <template v-else>确认一章后才会抽出地点（草稿章不自动进地泳道）。</template>
            </td>
          </tr>
          <tr v-for="p in places" :key="p.id">
            <th class="lane-name">
              <button class="ghost appear-chip" type="button" title="加入引用篮" @click="citePlace(p)">
                {{ p.name }}
              </button>
            </th>
            <td v-for="c in visible" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                v-if="c.locations.some((l) => l.id === p.id)"
                class="beat place-beat"
                type="button"
                :title="'打开第' + c.idx + '章并引用「' + p.name + '」'"
                @click="openPlaceInChapter(p, c)"
              >
                ●
              </button>
            </td>
          </tr>

          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="visible.length + 1">
              事
              <small v-if="eventRows.length" class="lane-count">{{ eventRows.length }}</small>
            </th>
          </tr>
          <tr v-if="!eventRows.length">
            <th class="lane-name">—</th>
            <td :colspan="visible.length" class="hint">
              章纲保存会产生「计划」事件；确认章后沉淀确认事件。灰底为计划，未写入正文事实。
            </td>
          </tr>
          <tr v-for="ev in eventRows" :key="ev.id" class="event-row">
            <th class="lane-name">
              <button
                class="ghost appear-chip event-name"
                :class="{ plan: plan(ev) }"
                type="button"
                :title="ev.summary || ev.title"
                @click="citeEvent(ev)"
              >
                {{ plan(ev) ? '计划·' : '' }}{{ ev.title || '事件' }}
              </button>
            </th>
            <td v-for="c in visible" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                v-if="ev.chapterId === c.id"
                class="beat event-beat"
                :class="{ plan: plan(ev) }"
                type="button"
                :title="(ev.summary || ev.title) + (ev.place ? ' · ' + ev.place : '')"
                @click="openEvent(ev)"
              >
                {{ ev.label || ev.title }}
              </button>
              <span v-else class="hint muted-dash">·</span>
            </td>
          </tr>
          <!-- 无独立 Event 记录但有章地点摘要时，补一行「章地点」提示 -->
          <tr v-if="eventRows.length && visible.some((c) => c.place && !c.events.length)">
            <th class="lane-name"><span class="hint">章地点（无事件卡）</span></th>
            <td v-for="c in visible" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <span v-if="c.place && !c.events.length" class="hint place-only" :title="c.place">
                {{ c.place }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else ref="scroll" class="track" tabindex="0" aria-label="按章节横向浏览">
      <article
        v-for="c in visible"
        :key="c.id"
        :class="{ current: c.id === work.chapter?.id, dropzone: over === c.id }"
        @dragover="hover($event, c.id)"
        @drop.prevent="drop({ chapterId: c.id, ord: Math.max(0, ...c.events.map((x) => x.ord)) + 1 })"
      >
        <header>
          <span>第 {{ c.idx }} 章</span>
          <small v-if="c.id === work.chapter?.id">当前</small>
          <small>{{ c.status === 'confirmed' ? '已确认' : '草稿' }}</small>
          <button class="ghost" @click="openChapter(c)">正文 ↗</button>
          <strong>{{ c.title || '未命名章节' }}</strong>
          <button class="ghost" @click="editor = { chapterId: c.id }">＋ 本章事件</button>
        </header>
        <section
          :draggable="e.source === 'planned'"
          @dragstart="startDrag($event, e)"
          @dragend="dragging = over = ''"
          @click.self="edit(e)"
          v-for="e in c.events"
          :key="e.id"
          :data-event="e.id"
          :class="{ plan: plan(e), chosen: selected === e.id, dim: filtered && !matches(e) }"
        >
          <div class="event-head">
            <b
              >{{
                plan(e) ? '计划' : derived(e) ? (c.status === 'confirmed' ? '整章概述' : '上次确认') : '事件'
              }}
              · {{ lineOf(e) }}</b
            >
            <button class="ghost" @click="citeEvent(e)">
              {{ cited.has('event:' + e.id) ? '已引用' : '＋ 引用' }}
            </button>
          </div>
          <button
            v-if="e.source === 'planned'"
            class="ghost move"
            title="拖到目标列，或点此选择位置"
            @click="moving = { event: e }"
          >
            ⠿ 移动
          </button>
          <button class="card-title" @click="edit(e)">{{ e.title || c.title || '事件详情' }}</button>
          <small
            >{{ when(e) }}
            {{ e.evidenceState === 'stale' ? '· 待重绑' : e.story.evidence ? '· 有原文' : '' }}</small
          >
          <p v-if="e.summary" @click="edit(e)">{{ e.summary }}</p>
          <p v-else-if="!e.title || e.title === c.title" class="hint">暂无事件摘要</p>
          <div v-if="e.actors.length || e.place" class="context">
            {{ derived(e) && e.actors.length ? '本章出场 · ' : ''
            }}{{ [...e.actors, e.place].filter(Boolean).join(' · ') }}
          </div>
        </section>
        <section v-if="!c.events.length || (c.summary && !c.events.some((e) => e.summary === c.summary))">
          <b>章节摘要</b>
          <p>{{ c.summary || '暂无记录，保存章纲或确认正文后显示事件。' }}</p>
        </section>
        <div v-if="c.locations.length" class="places">
          <button v-for="p in c.locations" :key="p.id" class="ghost" title="加入地点引用" @click="citePlace(p)">
            ＋ {{ p.name }}
          </button>
        </div>
        <h4>人物状态 · {{ c.people.length }}</h4>
        <button
          v-for="p in c.people"
          :key="p.id"
          class="person ghost"
          :class="{ selected: person.includes(p.id) }"
          title="跳到正文"
          @click="emit('jump', p.id, c.id)"
        >
          <strong>{{ p.name }}</strong
          ><small v-if="p.count">出场 {{ p.count }} 次</small>
          <span v-for="(fact, i) in p.facts" :key="i">{{ fact }}</span>
        </button>
        <small v-if="!c.people.length">暂无人物记录</small>
      </article>
    </div>
    <PlanMove
      v-if="moving"
      v-bind="moving"
      :story-axis="storyMode"
      :revision="revision"
      @close="moving = undefined"
      @saved="saved"
      @refresh="load"
    />
    <EventEditor
      v-if="editor && revision"
      v-bind="editor"
      :dirty="props.dirty"
      :events="events"
      :lines="lines"
      :places="placeNames"
      :revision="revision"
      @close="editor = undefined"
      @saved="saved"
      @refresh="load"
      @jump="jumpEvidence"
    />
  </div>
</template>

<style scoped>
.timeline {
  font:
    13px/1.55 system-ui,
    sans-serif;
}
.full {
  position: fixed;
  inset: 0;
  z-index: 1000;
}
.tools,
.filters,
.event-head,
header,
.places {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.tools,
.filters {
  padding: 10px 14px 0;
}
.tools strong {
  font-size: 15px;
}
.tools span {
  margin-right: auto;
}
button,
input,
select {
  padding: 5px 8px;
  font-size: 12px;
}
input:not([type='number']) {
  flex: 1 1 148px;
  min-width: 100px;
}
input[type='number'] {
  width: 68px;
}
select {
  max-width: 130px;
}
button.ghost:hover,
.person.selected {
  border-color: var(--seal);
  color: var(--seal);
  background: #fff5eb;
}
.threads {
  padding: 10px 14px;
  max-height: 32%;
  overflow: auto;
}
summary {
  cursor: pointer;
  color: var(--muted);
  font-size: 12px;
}
.item {
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
.item span {
  flex: 1 1 150px;
}
.timeline > p {
  margin: 20px;
}
.track {
  position: relative;
  overflow: auto;
  flex: 1;
  display: flex;
  align-items: stretch;
  border-top: 1px solid var(--line);
  background: var(--paper);
}
article {
  flex: 0 0 min(272px, 90%);
  min-width: 0;
  min-height: 100%;
  padding: 0 12px 24px;
  border-right: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.current {
  background: #f5e6d9;
}
header {
  position: sticky;
  top: 0;
  background: var(--paper);
  margin: 0 -12px 12px;
  padding: 12px;
  border-top: 3px solid var(--line);
  border-bottom: 1px solid var(--line);
}
.current header {
  background: #f5e6d9;
  border-top-color: var(--seal);
}
header span,
b,
.current header small:first-of-type {
  color: var(--seal);
}
header strong {
  flex-basis: 100%;
  font: bold 16px/1.5 serif;
}
header button,
.event-head button {
  margin-left: auto;
}
section {
  margin-bottom: 10px;
  padding: 12px;
  border-radius: 8px;
  background: #fffdf9;
  border: 1px solid var(--line);
}
section.plan {
  border: 1px dashed #819996;
  background: #f6faf8;
}
.plan b {
  color: #34665e;
}
.event-head {
  margin-bottom: 6px;
}
.event-head button {
  border: none;
  color: var(--muted);
  padding: 3px;
}
section p {
  margin: 5px 0;
  white-space: pre-line;
}
.context {
  border-top: 1px solid var(--line);
  padding-top: 7px;
  margin-top: 9px;
  font-size: 12px;
  color: #5e7066;
}
h4 {
  margin: 16px 0 6px;
  font-weight: 500;
  color: var(--muted);
}
.person {
  width: 100%;
  text-align: left;
  margin-bottom: 5px;
  background: var(--panel);
  padding: 8px;
}
small {
  color: var(--muted);
  font-size: 12px;
}
.person small {
  float: right;
}
.person span {
  display: block;
  margin-top: 4px;
}
.picker {
  position: relative;
  cursor: pointer;
}
.picker summary {
  padding: 4px;
  list-style: none;
}
.picker > div {
  position: absolute;
  right: 0;
  z-index: 8;
  background: var(--panel);
  padding: 12px;
  box-shadow: var(--shadow);
  border: 1px solid var(--line);
  width: 160px;
  max-height: 260px;
  overflow: auto;
}
.picker label {
  display: block;
  padding: 4px;
}
.picker input {
  min-width: 0;
  width: auto;
}
.story-grid {
  display: grid;
  overflow: auto;
  flex: 1;
  background: var(--paper);
  align-content: start;
}
.tick,
.lane,
.corner {
  background: var(--panel);
  padding: 12px;
  position: sticky;
  z-index: 2;
  font-weight: 600;
}
.tick,
.corner {
  top: 0;
  border-bottom: 2px solid var(--line);
}
.lane,
.corner {
  left: 0;
  border-right: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.corner {
  z-index: 3;
}
.tick small {
  display: block;
}
.slot {
  padding: 10px;
  border: 1px solid var(--line);
  min-height: 100px;
  overflow-wrap: anywhere;
}
.slot .current {
  border-left: 4px solid var(--seal);
}
section[data-event] {
  cursor: pointer;
}
section.chosen {
  outline: 2px solid var(--seal-soft);
}
section.dim:not(:hover) {
  opacity: 0.58;
}
.card-title {
  display: block;
  width: 100%;
  color: var(--ink);
  background: transparent;
  font-size: 15px;
  font-weight: bold;
  text-align: left;
  padding: 2px 0;
  overflow-wrap: anywhere;
}
.card-title:hover {
  color: var(--seal);
  text-decoration: underline;
}
section[draggable='true'] {
  cursor: grab;
}
button.move {
  float: right;
  cursor: grab;
  margin-bottom: 4px;
}
.dropzone {
  box-shadow: inset 0 0 0 2px var(--seal);
  background: #f7dfc7;
}
</style>
