<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { api, type StoryThread } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type Beat = { chapterId: string; count: number; facts: string[] | null }
type Lane = { characterId: string; name: string; beats: Beat[] }
type TimelineEvent = { id: string; title: string; summary: string; source: string; place: string; locationId: string; actorIds: string[] | null }
type Col = { id: string; idx: number; title: string; status: string; summary: string; events: TimelineEvent[] | null }
type Place = { id: string; name: string; chapters: number[] | null }

const work = useWorkStore()
const citations = useCitationStore()
const emit = defineEmits<{ jump: [characterId: string, chapterId: string]; open: [chapterId: string] }>()
const lanes = ref<Lane[]>([])
const cols = ref<Col[]>([])
const places = ref<Place[]>([])
const threads = ref<StoryThread[]>([])
const proposalCount = ref(0)
const err = ref('')
const threadTitle = ref('')
const threadDue = ref(0)

const query = ref('')
const person = ref('')
const place = ref('')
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
      lanes: Lane[]
      chapters: Col[]
      proposalCount: number
      places: Place[]
      threads: StoryThread[]
    }>(`/api/v1/works/${work.bundle.id}/timeline`)
    if (seq !== request) return
    lanes.value = res.lanes || []
    cols.value = res.chapters || []
    places.value = res.places || []
    threads.value = res.threads || []
    proposalCount.value = res.proposalCount || 0
  } catch (e: any) {
    if (seq === request) err.value = e.message || String(e)
  } finally {
    if (seq === request) loading.value = false
  }
}

async function addThread() {
  if (!work.bundle || !threadTitle.value.trim()) return
  await api.post(`/api/v1/works/${work.bundle.id}/threads`, {
    title: threadTitle.value.trim(),
    plantedChapter: work.chapter?.idx || 1,
    dueChapter: threadDue.value,
  })
  threadTitle.value = ''
  await load()
}

async function resolveThread(id: string) {
  await api.post(`/api/v1/threads/${id}/resolve`)
  await load()
}

async function deferThread(id: string) {
  await api.post(`/api/v1/threads/${id}/defer`, { by: 1 })
  await load()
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

const names = computed(() => new Map(work.characters.filter(c => c.status !== 'ignored').map(c => [c.id, c.name])))
const chapters = computed(() => {
  const items = cols.value.map(c => ({
    ...c,
    events: (c.events || []).map(e => ({
      ...e, actors: (e.actorIds || []).map(id => names.value.get(id)).filter(Boolean),
    })),
    people: [] as (Beat & { id: string; name: string })[],
    locations: places.value.filter(p => p.chapters?.includes(c.idx) || c.events?.some(e => e.locationId === p.id)),
  }))
  const byId = new Map(items.map(c => [c.id, c]))
  for (const lane of lanes.value) {
    for (const beat of lane.beats) {
      byId.get(beat.chapterId)?.people.push({ ...beat, id: lane.characterId, name: lane.name })
    }
  }
  return items
})
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return chapters.value.filter(c => {
    if (person.value && !c.people.some(p => p.id === person.value) &&
        !c.events.some(e => e.actorIds?.includes(person.value))) return false
    if (place.value && !c.locations.some(p => p.id === place.value)) return false
    return !term || [`第${c.idx}章`, c.title, c.summary, ...c.locations.map(p => p.name),
      ...c.events.flatMap(e => [e.title, e.summary, e.place, ...e.actors]),
      ...c.people.flatMap(p => [p.name, ...(p.facts || [])]),
    ].join(' ').toLowerCase().includes(term)
  })
})
const cited = computed(() => new Set(citations.items.map(item => item.id)))
const openThreads = computed(() => threads.value.filter(t => t.status !== 'resolved'))

function resetFilters() {
  query.value = person.value = place.value = ''
}

async function locate() {
  await nextTick()
  if (!scroll.value) return
  const current = scroll.value.querySelector<HTMLElement>('.current')
  scroll.value.scrollLeft = current ? current.offsetLeft - (scroll.value.clientWidth - current.offsetWidth) / 2 : 0
}

function goCurrent() {
  if (!visible.value.some(c => c.id === work.chapter?.id)) resetFilters()
  if (scroll.value) scroll.value.scrollTop = 0
  void locate()
}

function escape(e: KeyboardEvent) {
  if (e.key === 'Escape') full.value = false
}
watch(full, enabled => {
  if (enabled) window.addEventListener('keydown', escape)
  else window.removeEventListener('keydown', escape)
  void locate()
})
onUnmounted(() => window.removeEventListener('keydown', escape))
watch(() => work.bundle?.id, () => {
  request++
  cols.value = []
  lanes.value = []
  places.value = []
  threads.value = []
  threadTitle.value = ''
  resetFilters()
})
watch(() => work.chapter?.idx, idx => { threadDue.value = (idx || 1) + 1 }, { immediate: true })
watch([() => work.midView, () => work.bundle, () => work.chapter?.status, () => work.bundle?.events?.length], async () => {
  if (work.midView !== 'timeline') {
    full.value = false
    return
  }
  await load()
  goCurrent()
}, { immediate: true })
watch(() => work.chapter?.id, () => { if (work.midView === 'timeline') goCurrent() })
watch([query, person, place], () => { if (scroll.value) scroll.value.scrollLeft = 0 })
</script>

<template>
  <div class="timeline" :class="{ full }">
    <div class="tools">
      <strong>剧情时间线</strong>
      <span class="hint">{{ visible.length }} / {{ cols.length }} 章</span>
      <button class="ghost" :disabled="!cols.length" @click="goCurrent">定位当前章</button>
      <button class="ghost" :aria-pressed="full" @click="full = !full">{{ full ? '退出全屏' : '全屏' }}</button>
    </div>
    <div class="filters">
      <input v-model="query" type="search" aria-label="搜索章节" placeholder="搜章节、事件或人物状态" />
      <select v-model="person" aria-label="按人物筛选章节">
        <option value="">全部人物</option>
        <option v-for="[id, name] in names" :key="id" :value="id">{{ name }}</option>
      </select>
      <select v-model="place" aria-label="按地点筛选章节">
        <option value="">全部地点</option>
        <option v-for="p in places" :key="p.id" :value="p.id">{{ p.name }}</option>
      </select>
      <button v-if="query || person || place" class="ghost" @click="resetFilters">重置</button>
    </div>
    <details class="threads">
      <summary>未收线索 {{ openThreads.length }} · {{ openThreads.filter(t => threadTone(t)).length }} 条到期或逾期
        <span v-if="proposalCount">　待采用建议 {{ proposalCount }} 条</span>
      </summary>
      <div v-for="th in openThreads" :key="th.id" class="item" :class="threadTone(th)">
        <span>{{ th.title }} · 第{{ th.plantedChapter }}章种下
          <template v-if="th.dueChapter"> · 第{{ th.dueChapter }}章到期</template>
          {{ threadTone(th) === 'overdue' ? ' · 已逾期' : threadTone(th) ? ' · 本章到期' : '' }}
        </span>
        <button class="ghost" @click="deferThread(th.id)">延后一章</button>
        <button class="ghost" @click="resolveThread(th.id)">收回</button>
      </div>
      <form v-if="work.chapter" class="filters" @submit.prevent="addThread">
        <input v-model="threadTitle" :placeholder="`第${work.chapter.idx}章新线索`" required />
        <label>到期章 <input v-model.number="threadDue" type="number" min="1" required /></label>
        <button>记下</button>
      </form>
    </details>
    <p v-if="err" class="err">{{ err }} <button @click="load">重试</button></p>
    <p v-else-if="loading && !cols.length">正在加载时间线…</p>
    <p v-else-if="!cols.length">还没有章节。先写或导入一章。</p>
    <p v-else-if="!visible.length">没有匹配的章节。<button class="ghost" @click="resetFilters">清空筛选</button></p>
    <div v-else ref="scroll" class="track" tabindex="0" aria-label="按章节横向浏览">
      <article v-for="c in visible" :key="c.id" :class="{ current: c.id === work.chapter?.id }">
        <header>
          <span>第 {{ c.idx }} 章</span>
          <small v-if="c.id === work.chapter?.id">当前</small>
          <small>{{ c.status === 'confirmed' ? '已确认' : '草稿' }}</small>
          <button class="ghost" @click="emit('open', c.id)">正文 ↗</button>
          <strong>{{ c.title || '未命名章节' }}</strong>
        </header>
        <section v-for="e in c.events" :key="e.id" :class="{ plan: e.source === 'plan' }">
          <div class="event-head">
            <b>{{ e.source === 'plan' ? '计划' : e.source === 'confirm' ? (c.status === 'confirmed' ? '正文' : '上次确认') : '事件' }}</b>
            <button class="ghost" @click="citations.upsert({ id: 'event:' + e.id, kind: 'event', label: '事件·' + e.title, preview: e.summary })">
              {{ cited.has('event:' + e.id) ? '已引用' : '＋ 引用' }}
            </button>
          </div>
          <strong v-if="e.title && e.title !== c.title">{{ e.title }}</strong>
          <p v-if="e.summary">{{ e.summary }}</p>
          <p v-else-if="!e.title || e.title === c.title" class="hint">暂无事件摘要</p>
          <div v-if="e.actors.length || e.place" class="context">{{ [...e.actors, e.place].filter(Boolean).join(' · ') }}</div>
        </section>
        <section v-if="!c.events.length || (c.summary && !c.events.some(e => e.summary === c.summary))">
          <b>章节摘要</b>
          <p>{{ c.summary || '暂无记录，保存章纲或确认正文后显示事件。' }}</p>
        </section>
        <div v-if="c.locations.length" class="places">
          <button v-for="p in c.locations" :key="p.id" class="ghost" title="加入地点引用" @click="citePlace(p)">＋ {{ p.name }}</button>
        </div>
        <h4>人物状态 · {{ c.people.length }}</h4>
        <button v-for="p in c.people" :key="p.id" class="person ghost" :class="{ selected: person === p.id }"
          title="跳到正文" @click="emit('jump', p.id, c.id)">
          <strong>{{ p.name }}</strong><small v-if="p.count">出场 {{ p.count }} 次</small>
          <span v-for="(fact, i) in p.facts" :key="i">{{ fact }}</span>
        </button>
        <small v-if="!c.people.length">暂无人物记录</small>
      </article>
    </div>
  </div>
</template>

<style scoped>
.timeline { font: 13px/1.55 system-ui, sans-serif; }
.full { position: fixed; inset: 0; z-index: 1000; }
.tools, .filters, .event-head, header, .places { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.tools, .filters { padding: 10px 14px 0; }
.tools strong { font-size: 15px; }
.tools span { margin-right: auto; }
button, input, select { padding: 5px 8px; font-size: 12px; }
input:not([type=number]) { flex: 1 1 148px; min-width: 100px; }
input[type=number] { width: 68px; }
select { max-width: 130px; }
button.ghost:hover, .person.selected { border-color: var(--seal); color: var(--seal); background: #fff5eb; }
.threads { padding: 10px 14px; max-height: 32%; overflow: auto; }
summary { cursor: pointer; color: var(--muted); font-size: 12px; }
.item { flex-wrap: wrap; overflow-wrap: anywhere; }
.item span { flex: 1 1 150px; }
.timeline > p { margin: 20px; }
.track { position: relative; overflow: auto; flex: 1; display: flex; align-items: stretch; border-top: 1px solid var(--line); background: var(--paper); }
article { flex: 0 0 min(272px, 90%); min-width: 0; min-height: 100%; padding: 0 12px 24px; border-right: 1px solid var(--line); overflow-wrap: anywhere; }
.current { background: #f5e6d9; }
header { position: sticky; top: 0; background: var(--paper); margin: 0 -12px 12px; padding: 12px; border-top: 3px solid var(--line); border-bottom: 1px solid var(--line); }
.current header { background: #f5e6d9; border-top-color: var(--seal); }
header span, b, .current header small:first-of-type { color: var(--seal); }
header strong { flex-basis: 100%; font: bold 16px/1.5 serif; }
header button, .event-head button { margin-left: auto; }
section { margin-bottom: 10px; padding: 12px; border-radius: 8px; background: #fffdf9; border: 1px solid var(--line); }
.plan { border: 1px dashed #819996; background: #f6faf8; }
.plan b { color: #34665e; }
.event-head { margin-bottom: 6px; }
.event-head button { border: none; color: var(--muted); padding: 3px; }
section p { margin: 5px 0; white-space: pre-line; }
.context { border-top: 1px solid var(--line); padding-top: 7px; margin-top: 9px; font-size: 12px; color: #5e7066; }
h4 { margin: 16px 0 6px; font-weight: 500; color: var(--muted); }
.person { width: 100%; text-align: left; margin-bottom: 5px; background: var(--panel); padding: 8px; }
small { color: var(--muted); font-size: 12px; }
.person small { float: right; }
.person span { display: block; margin-top: 4px; }
</style>
