<script setup lang="ts">
import { computed, ref, watch, nextTick, onUnmounted, shallowRef } from 'vue'
import { api, type StoryThread } from '../../api'
import { useWorkStore } from '../../stores/work'
import { useAgentStore } from '../../stores/agent'
import { tickLabel } from '../timeline/story'
import {
  evidenceMatches,
  planned,
  projectChapter,
  timeSort,
  type Beat,
  type Entry,
  type Excerpt,
  type Projection,
} from './projection'
import SceneStrip from './SceneStrip.vue'
import RelationLens from './RelationLens.vue'
import RelationEditor from './RelationEditor.vue'
import type { Edit } from './relation'
import TrackGrid from './TrackGrid.vue'

const props = defineProps<{ dirty: (id: string) => boolean }>()
const emit = defineEmits<{
  read: [id: string, start?: number, quote?: string]
  timeline: [id: string, eventId?: string]
  create: []
  import: []
}>()
const work = useWorkStore(),
  agent = useAgentStore()
const active = computed(() => work.midView === 'storyCanvas')
const all = computed(() => work.bundle?.chapters ?? [])
const grid = ref<InstanceType<typeof TrackGrid>>(),
  panel = ref<HTMLElement>()
const data = shallowRef<Projection>()
const browse = ref(''),
  cut = ref(''),
  selected = ref(''),
  expanded = ref(''),
  threadId = ref('')
const plans = ref(true),
  showThreads = ref(true),
  allThreads = ref(false),
  allPeople = ref(false),
  full = ref(false)
const focus = ref<string[]>([]),
  query = ref(''),
  width = ref(184)
const mode = ref<'grid' | 'list' | 'time' | 'relations' | 'scenes' | 'causes'>('grid')
const lens = computed(() => mode.value === 'relations')
const structure = computed(() => mode.value === 'scenes' || mode.value === 'causes')
const sceneRevision = ref('')
const sceneKey = ref(''),
  causeKey = ref('')
function jumpScene(id: string, ch: string) {
  mode.value = 'scenes'
  if (ch !== browse.value) selectChapter(ch)
  sceneKey.value = id
}
function trackCause(id: string) {
  causeKey.value = id
  mode.value = 'causes'
}
watch(
  () => work.canvasSplit,
  (p) => {
    if (p?.chapterId) jumpScene('', p.chapterId)
  },
)
watch(browse, () => {
  causeKey.value = ''
})
const editing = ref<Edit>(),
  saved = ref(''),
  person = ref(''),
  relationId = ref('')
function selectRelation(id: string, line: string) {
  person.value = id
  relationId.value = line
}
function showSource(entry: Entry) {
  mode.value = 'grid'
  open(entry)
}
function finishEdit(id: string) {
  editing.value = undefined
  saved.value = id
  info.value = '关系已保存'
}
watch([lens, active], () => {
  editing.value = undefined
  selectRelation('', '')
})
const loading = ref(false),
  err = ref(''),
  info = ref(''),
  evidence = ref<Excerpt>(),
  checking = ref(false)
const event = computed(() => data.value?.events.find((e) => e.id === selected.value))
const chapters = computed(() => data.value?.chapters ?? [])
const current = computed(() => chapters.value.find((c) => c.id === browse.value))
const chapterInfo = computed(() =>
  data.value && current.value ? projectChapter(data.value, current.value, focus.value) : null,
)
const thread = computed(() => data.value?.threads.find((t) => t.id === threadId.value))
const names = computed(() => new Map(data.value?.tracks.map((p) => [p.id, p.name])))
const name = (id: string) => names.value.get(id) ?? '未知'
const chapterNo = (id: string) => all.value.find((ch) => ch.id === id)?.idx
const indexOf = (id: string) => all.value.findIndex((c) => c.id === id)
const scope = computed<'through' | 'author'>(() => (cut.value ? 'through' : 'author'))
const base = () => '/api/v1/works/' + work.bundle!.id + '/story-canvas'
const args = () => ({ scope: scope.value, throughChapterId: cut.value, includePlans: plans.value })
function params(from: string) {
  return new URLSearchParams({ ...args(), includePlans: String(plans.value), fromChapterId: from }).toString()
}
const groups = computed(() =>
  data.value ? chapters.value.map((c) => projectChapter(data.value!, c, focus.value)) : [],
)
const candidates = computed(() => {
  const set = new Set<string>()
  const nearby = chapterInfo.value
  const near = (id: string) => Number(nearby?.byPerson.has(id) || nearby?.present.has(id) || false)
  for (const c of groups.value) {
    for (const id of c.byPerson.keys()) set.add(id)
    for (const id of c.present) set.add(id)
  }
  const people = data.value?.tracks ?? []
  if (focus.value.length) return people.filter((p) => focus.value.includes(p.id))
  return [...people].sort(
    (a, b) =>
      near(b.id) - near(a.id) ||
      Number(set.has(b.id)) - Number(set.has(a.id)) ||
      Number(b.pinned) - Number(a.pinned),
  )
})
const people = computed(() => {
  // Pick the most relevant subset, but retain a stable track order while browsing.
  const ids = new Set(candidates.value.slice(0, allPeople.value ? undefined : 10).map((p) => p.id))
  const rows = (data.value?.tracks ?? []).filter((p) => ids.has(p.id))
  if (!focus.value.length && (groups.value.some((c) => c.byPerson.has('')) || !rows.length))
    rows.push({ id: '', name: '其他事件', pinned: false })
  return rows
})
const threads = computed(() => {
  if (!showThreads.value) return []
  const rank = (t: StoryThread) =>
    t.points?.some((p) => p.chapterId === browse.value)
      ? 0
      : t.status === 'open' && t.dueChapter && t.dueChapter < (current.value?.idx ?? 0)
        ? 1
        : 2
  return [...(data.value?.threads ?? [])]
    .sort((a, b) => rank(a) - rank(b))
    .slice(0, allThreads.value ? undefined : 4)
})
const results = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return []
  return [
    ...(data.value?.tracks ?? []).map((p) => ({ kind: '人物', id: p.id, label: p.name })),
    ...(data.value?.events ?? []).map((e) => ({ kind: '事件', id: e.id, label: e.title })),
    ...chapters.value.map((c) => ({ kind: '章节', id: c.id, label: c.title })),
  ]
    .filter((x) => x.label.toLowerCase().includes(q))
    .slice(0, 12)
})
const order = computed(() => {
  const list = groups.value.flatMap((g) => g.events)
  return mode.value === 'time' ? list.sort(timeSort) : list
})
const hidden = computed(() => event.value && !order.value.some((e) => e.id === selected.value))
const canLocate = computed(() => {
  const body = work.bundle?.chapters.find((c) => c.id === browse.value)?.body
  return evidence.value && body != null && !props.dirty(browse.value) && evidenceMatches(body, evidence.value)
})
function time(e: Beat) {
  const t = e.time,
    p = e.timing
  const relative = (
    { before: '之前', after: '之后', same: '同时', relative: '偏移 ' + (t.delta || 0) + ' 分钟' } as Record<
      string,
      string
    >
  )[t.mode]
  const stamp =
    p.start != null
      ? tickLabel(p.clock, p.start) +
        (p.end != null && p.end > p.start + 1 ? ' 至 ' + tickLabel(p.clock, p.end) : '')
      : '时间未定'
  return [stamp, t.raw, e.anchorTitle && '「' + e.anchorTitle + '」' + (relative || '')]
    .filter(Boolean)
    .join(' · ')
}
function overdue(t: StoryThread) {
  return t.status === 'open' && t.dueChapter > 0 && t.dueChapter < (current.value?.idx ?? 0)
}
function label(e: Beat) {
  return planned(e) ? '计划' : e.actorIds.length > 1 ? '共同参与' : '事件'
}
function resetSelection() {
  selected.value = ''
  threadId.value = ''
  info.value = ''
  evidence.value = undefined
  checking.value = false
  checkSeq++
}
let seq = 0,
  checkSeq = 0
let pending: AbortController | undefined, proof: AbortController | undefined
const overview = ref(false)
const blocks = computed(() => {
  const available = cut.value ? all.value.slice(0, indexOf(cut.value) + 1) : all.value
  return Array.from({ length: Math.ceil(available.length / 24) }, (_, i) => {
    const slice = available.slice(i * 24, i * 24 + 24)
    return {
      id: slice[0]!.id,
      label: '第 ' + slice[0]!.idx + ' – ' + slice.at(-1)!.idx + ' 章 · ' + slice.length + ' 章',
      title: slice[0]!.title + ' … ' + slice.at(-1)!.title,
    }
  })
})
async function load(id = browse.value, entry?: Entry, from = '', restore = false) {
  if (!work.bundle || !active.value) return
  pending?.abort()
  pending = new AbortController()
  const signal = pending.signal
  const token = ++seq
  loading.value = true
  err.value = ''
  if (!restore) resetSelection()
  const maxIndex = cut.value ? indexOf(cut.value) : all.value.length - 1
  if (indexOf(id) > maxIndex) id = cut.value
  const i = Math.max(0, indexOf(id))
  const first = from || all.value[Math.floor(i / 24) * 24]?.id || ''
  try {
    const d = await api.get<Projection>(base() + '/overview?' + params(first), signal)
    if (token !== seq || !active.value) return
    data.value = d
    browse.value = d.chapters.find((c) => c.id === id)?.id ?? d.chapters[0]?.id ?? ''
    const newFocus = (entry?.person ? [entry.person] : focus.value).filter((p) =>
      d.tracks.some((t) => t.id === p),
    )
    if (newFocus.join(',') !== focus.value.join(',')) focus.value = newFocus
    const key = entry?.eventId || (restore ? selected.value : '')
    const target = d.events.find((e) => e.id === key)
    if (target) {
      void choose(target, !restore)
    } else if (selected.value) resetSelection()
    if (!restore) {
      await nextTick()
      if (token !== seq) return
      void grid.value?.locate(browse.value)
    }
    if (entry?.range && !props.dirty(browse.value)) {
      const { start, end } = entry.range
      const result = await api.get<{ eventIds: string[] }>(
        base() + '/chapters/' + browse.value + '?' + params(browse.value) + '&start=' + start + '&end=' + end,
        signal,
      )
      if (token !== seq || !active.value) return
      const target = d.events.find((e) => result.eventIds.includes(e.id))
      if (target && result.eventIds.length === 1) {
        void choose(target)
        return
      }
      info.value = target ? '该选区匹配多条证据，请选择具体事件。' : '该选区没有匹配的有效事件证据。'
    }
  } catch (e: any) {
    if (token === seq) {
      err.value = e.message || '读取失败'
      data.value = undefined
    }
  } finally {
    if (token === seq) loading.value = false
  }
}
function open(entry: Entry = {}) {
  if ((lens.value || structure.value) && (entry.eventId || entry.range || entry.person)) mode.value = 'grid'
  if (entry.person || entry.eventId || entry.range) {
    focus.value = []
    if (!cut.value) plans.value = true
  }
  if (entry.chapterId && cut.value && indexOf(entry.chapterId) > indexOf(cut.value))
    entry = { chapterId: cut.value }
  void load(entry.chapterId || browse.value || work.chapter?.id, entry)
}
defineExpose({ open })
function getEvidence(e: Beat) {
  proof?.abort()
  proof = new AbortController()
  return api.get<Excerpt>(base() + '/events/' + e.id + '/evidence?' + params(e.chapterId), proof.signal)
}
async function choose(e: Beat, scroll = true) {
  resetSelection()
  selected.value = e.id
  browse.value = e.chapterId
  if (scroll) {
    if (!focus.value.length && e.actorIds.length && !people.value.some((p) => e.actorIds.includes(p.id)))
      allPeople.value = true
    void grid.value?.locate(
      e.chapterId,
      e.actorIds.find((p) => !focus.value.length || focus.value.includes(p)),
    )
    if (panel.value) panel.value.scrollTop = 0
  }
  const token = ++checkSeq
  checking.value = true
  try {
    const x = await getEvidence(e)
    if (token === checkSeq) evidence.value = x
  } catch {
    if (token === checkSeq) info.value = '证据读取失败，请刷新。'
  } finally {
    if (token === checkSeq) checking.value = false
  }
}
function selectChapter(id: string, expand = false) {
  resetSelection()
  if (!chapters.value.some((c) => c.id === id)) {
    void load(id)
    return
  }
  browse.value = id
  expanded.value = expand ? id : expanded.value === id ? '' : id
  void grid.value?.locate(id)
  if (panel.value) panel.value.scrollTop = 0
}
function toggle(id: string) {
  if (!id) {
    focus.value = []
    return
  }
  focus.value = focus.value.includes(id)
    ? focus.value.filter((p) => p !== id)
    : [...focus.value.slice(-1), id]
}
function selectThread(t: StoryThread, id: string) {
  resetSelection()
  threadId.value = t.id
  if (chapters.value.some((c) => c.id === id)) browse.value = id
  if (panel.value) panel.value.scrollTop = 0
}
function search(x: { kind: string; id: string }) {
  query.value = ''
  if (x.kind === '人物') toggle(x.id)
  if (x.kind === '章节') selectChapter(x.id)
  if (x.kind === '事件') {
    focus.value = []
    choose(data.value!.events.find((e) => e.id === x.id)!)
  }
}
function limitHere() {
  cut.value = cut.value ? '' : browse.value
  plans.value = !cut.value
  query.value = ''
  data.value = undefined
  void load()
}
function goGroup(id: string) {
  overview.value = false
  void load(id)
}
function resetBook() {
  cut.value = ''
  focus.value = []
  void load('')
}
function escape() {
  if (overview.value) overview.value = false
  else if (query.value) query.value = ''
  else if (selected.value || threadId.value) resetSelection()
  else if (focus.value.length) focus.value = []
  else full.value = false
}
function read() {
  const x = evidence.value
  if (canLocate.value && x) emit('read', browse.value, x.start, x.quote)
  else emit('read', browse.value)
}
watch(
  [active, () => work.bundle, () => agent.contentRev],
  ([on]) => {
    if (!on) {
      seq++
      loading.value = false
      checkSeq++
      pending?.abort()
      proof?.abort()
      full.value = false
      work.storyCanvasView = undefined
      return
    }
    if (!loading.value) void load(browse.value || work.chapter?.id, undefined, chapters.value[0]?.id, true)
  },
  { immediate: true },
)
watch(
  [
    data,
    active,
    loading,
    browse,
    selected,
    focus,
    lens,
    person,
    relationId,
    structure,
    sceneKey,
    sceneRevision,
    () => props.dirty(browse.value),
    causeKey,
    mode,
  ],
  () => {
    const d = data.value
    work.storyCanvasView =
      active.value && !loading.value && d && browse.value
        ? {
            ...args(),
            fromChapterId: d.chapters[0]?.id || '',
            browseChapterId: browse.value,
            sceneRevision: sceneRevision.value,
            dirty: props.dirty(browse.value),
            sceneLens: structure.value,
            causeId: mode.value === 'causes' ? causeKey.value : '',
            sceneId: mode.value === 'scenes' ? sceneKey.value : '',
            relationLens: lens.value,
            relationId: lens.value ? relationId.value : '',
            focusIds: lens.value ? (person.value ? [person.value] : []) : focus.value,
            eventId:
              mode.value === 'causes'
                ? data.value?.events.some((e) => e.id === causeKey.value && e.chapterId === browse.value)
                  ? causeKey.value
                  : ''
                : lens.value && event.value && planned(event.value)
                  ? ''
                  : selected.value,
            viewRevision: d.viewRevision,
          }
        : undefined
  },
  { flush: 'sync' },
)
watch(mode, () => nextTick(() => grid.value?.locate(browse.value)))
onUnmounted(() => {
  seq++
  checkSeq++
  pending?.abort()
  proof?.abort()
  work.storyCanvasView = undefined
})
</script>
<template>
  <section class="story-map" :class="{ full }" @keydown.esc.stop="escape">
    <header class="tools">
      <div class="modes">
        <button :aria-pressed="mode === 'grid'" @click="mode = 'grid'">人物故事线</button>
        <button :aria-pressed="mode === 'list'" @click="mode = 'list'">按章读</button>
        <button :aria-pressed="mode === 'time'" @click="mode = 'time'">发生顺序</button>
        <button :aria-pressed="lens" @click="mode = 'relations'">动态关系</button>
        <button :aria-pressed="mode === 'scenes'" @click="mode = 'scenes'">章内场景</button>
        <button :aria-pressed="mode === 'causes'" @click="trackCause(selected)">因果图</button>
      </div>
      <div v-if="!lens && !structure" class="find">
        <input
          v-model="query"
          placeholder="查人物 / 本页事件"
          aria-label="查人物或本页事件"
          @keydown.enter="results[0] && search(results[0])"
        />
        <div v-if="query" class="matches">
          <button v-for="x in results" :key="x.kind + x.id" @click="search(x)">
            {{ x.kind }} · {{ x.label }}
          </button>
          <p v-if="!results.length">当前范围无匹配</p>
        </div>
      </div>
      <button @click="load(browse, undefined, chapters[0]?.id, true)">刷新</button>
      <button @click="full = !full">{{ full ? '退出全屏' : '全屏' }}</button>
    </header>
    <div v-if="!lens" class="filters">
      <button v-if="blocks.length > 1" @click="overview = !overview" :aria-pressed="overview">
        全书分组
      </button>
      <select
        :value="browse"
        aria-label="浏览章节"
        @change="selectChapter(($event.target as HTMLSelectElement).value)"
      >
        <option v-for="ch in all.slice(0, cut ? indexOf(cut) + 1 : undefined)" :key="ch.id" :value="ch.id">
          第 {{ ch.idx }} 章 · {{ ch.title }}
        </option>
      </select>
      <button :disabled="!browse" :aria-pressed="!!cut" @click="limitHere">
        {{ cut ? '截至第 ' + chapterNo(cut) + ' 章 · 解除' : '作者全览 · 截至本章' }}
      </button>
      <button
        v-if="work.chapter"
        :disabled="!!cut && indexOf(work.chapter.id) > indexOf(cut)"
        @click="selectChapter(work.chapter!.id)"
      >
        回写作章 {{ work.chapter.idx }}
      </button>
      <label v-if="!structure"><input type="checkbox" v-model="plans" @change="load()" />计划</label>
      <label v-if="!structure"><input type="checkbox" v-model="showThreads" />伏笔</label>
    </div>
    <div v-if="overview && !lens" class="blocks">
      <button v-for="b in blocks" :key="b.id" @click="goGroup(b.id)">
        {{ b.label }}<small>{{ b.title }}</small>
      </button>
    </div>
    <div v-if="data && !lens && !structure" class="legend">
      <template v-if="focus.length">
        <button v-for="id in focus" :key="id" class="chip" @click="toggle(id)">{{ name(id) }} ×</button>
        <button @click="toggle('')">清空聚焦</button>
        <span v-if="focus.length === 1">再搜一人看交集</span>
      </template>
      <span v-else>● 参与　○ 提及　◇ 伏笔　虚框 计划</span>
      <span class="grow"></span>
      <button v-if="candidates.length > 10" @click="allPeople = !allPeople">
        {{ allPeople ? '收起人物' : '另 ' + (candidates.length - 10) + ' 人' }}
      </button>
      <button v-if="showThreads && data.threads.length > 4" @click="allThreads = !allThreads">
        {{ allThreads ? '收起伏笔' : '全部伏笔 ' + data.threads.length }}
      </button>
      <template v-if="mode === 'grid'">
        <button aria-label="缩小" :disabled="width <= 144" @click="width -= 20">−</button>
        <button aria-label="重置缩放" @click="width = 184">{{ Math.round((width / 184) * 100) }}%</button>
        <button aria-label="放大" :disabled="width >= 304" @click="width += 20">＋</button>
      </template>
    </div>
    <div v-if="err" role="alert" class="empty">
      {{ err }}
      <button @click="resetBook">重新读取全书</button>
    </div>
    <div v-else-if="!all.length" class="empty">
      从第一章开始建立人物故事线。<button @click="emit('create')">新建章节</button
      ><button @click="emit('import')">导入正文</button>
    </div>
    <div
      v-else-if="data && current && chapterInfo"
      v-show="!lens && !structure"
      class="content"
      :class="{ busy: loading }"
    >
      <main>
        <TrackGrid
          ref="grid"
          v-show="mode === 'grid'"
          :data="data"
          :people="people"
          :focus="focus"
          :threads="threads"
          :chapter="browse"
          :selected="selected"
          :expanded="expanded"
          :width="width"
          @browse="selectChapter"
          @more="(id) => selectChapter(id, true)"
          @choose="choose"
          @focus="toggle"
          @thread="selectThread"
        />
        <div v-if="mode === 'list'" class="reader">
          <article v-for="g in groups" :key="g.ch.id">
            <button class="chapter-title" @click="selectChapter(g.ch.id)">
              第 {{ g.ch.idx }} 章 · {{ g.ch.title }}
            </button>
            <p>{{ g.ch.summary || '暂无概述' }}</p>
            <p v-if="g.present.size">章内出场 · {{ Array.from(g.present).map(name).join('、') }}</p>
            <button
              v-for="e in g.events"
              :key="e.id"
              class="item"
              :aria-pressed="selected === e.id"
              @click="choose(e)"
            >
              {{ label(e) }} · {{ e.title
              }}<small
                >{{ e.actorIds.map(name).join('、') || '无参与记录' }}
                {{ e.mentionIds.length ? ' · 提及 ' + e.mentionIds.map(name).join('、') : '' }}</small
              >
            </button>
            <small v-if="!g.events.length">没有匹配事件</small>
            <button
              v-for="t in threads.filter(
                (t) => t.points?.some((p) => p.chapterId === g.ch.id) || t.dueId === g.ch.id,
              )"
              :key="t.id"
              @click="selectThread(t, g.ch.id)"
            >
              ◇ {{ t.title }}
            </button>
          </article>
        </div>
        <div v-if="mode === 'time'" class="reader">
          <p>本页按发生时间分组 · 不同纪年独立排列，重叠区间不推断先后。</p>
          <template v-for="(e, i) in order" :key="e.id">
            <h4 v-if="!i || order[i - 1]?.timing.clock !== e.timing.clock">
              {{
                e.timing.clock === 'day'
                  ? '故事日'
                  : e.timing.clock === 'date'
                    ? '日期'
                    : e.timing.clock || '时间未定'
              }}
            </h4>
            <button class="item" :aria-pressed="selected === e.id" @click="choose(e)">
              {{ time(e) }}<small>第 {{ chapterNo(e.chapterId) }} 章 · {{ label(e) }} · {{ e.title }}</small>
            </button>
          </template>
          <p v-if="!order.length">没有可对照的事件。</p>
        </div>
        <footer>
          <button :disabled="!data.prevCursor" @click="load(data.prevCursor, undefined, data.prevCursor)">
            上一页
          </button>
          <span>{{ chapters[0]?.idx }} – {{ chapters.at(-1)?.idx }} 章 · {{ order.length }} 项</span>
          <button :disabled="!data.nextCursor" @click="load(data.nextCursor, undefined, data.nextCursor)">
            下一页
          </button>
        </footer>
      </main>
      <aside ref="panel" aria-label="故事详情">
        <div class="eyebrow">
          浏览 · 第 {{ current.idx }} 章
          <button v-if="event || thread" @click="resetSelection">返回本章</button>
        </div>
        <p v-if="info">{{ info }}</p>
        <p v-if="dirty(browse)" class="warn">正文有未保存修改，画布展示已保存版本。</p>
        <template v-if="event">
          <h3>{{ event.title }}</h3>
          <small
            >{{ planned(event) ? '独立计划' : '剧情事件' }} · {{ event.line || '主线' }} {{ event.place }}
            {{ event.matchState }}</small
          >
          <p v-if="hidden">已被筛选隐藏 <button @click="toggle('')">显示所选</button></p>
          <button v-if="event.source === 'manual'" @click="editing = { event }">记录关系变化</button>
          <template v-if="['manual', 'planned'].includes(event.source)">
            <button @click="mode = 'scenes'">查看场景 / 归场</button>
            <button @click="trackCause(event.id)">追踪因果</button>
          </template>
          <p>{{ event.summary || '暂无事件摘要' }}</p>
          <p>
            参与 <button v-for="p in event.actorIds" :key="p" @click="toggle(p)">{{ name(p) }}</button
            >{{ event.actorIds.length ? '' : '未记录' }}
          </p>
          <p v-if="event.mentionIds.some((id) => !event?.actorIds.includes(id))">
            仅提及 ·
            {{
              event.mentionIds
                .filter((id) => !event?.actorIds.includes(id))
                .map(name)
                .join('、')
            }}
          </p>
          <p>发生 · {{ time(event) }}</p>
          <div v-if="checking">核对原文…</div>
          <blockquote v-else-if="evidence?.state === 'bound'">
            {{ evidence.prefix }}<mark>{{ evidence.quote }}</mark
            >{{ evidence.suffix }}
          </blockquote>
          <p v-else-if="!planned(event)" class="warn">
            {{ evidence?.state === 'stale' ? '原文已变化，请重新核对绑定。' : '未绑定原文，只能打开章节。' }}
          </p>
          <button class="primary" @click="read">{{ canLocate ? '定位原文' : '打开章节' }}</button>
          <button @click="emit('timeline', browse, event.id)">去时间线</button>
          <div
            v-for="t in data.threads.filter((t) => t.points?.some((p) => p.eventId === event?.id))"
            :key="t.id"
          >
            <button @click="selectThread(t, browse)">◇ {{ t.title }}</button>
          </div>
        </template>
        <template v-else-if="thread">
          <h3>◇ {{ thread.title }}</h3>
          <p>
            {{
              thread.status === 'unknown'
                ? '历史状态未完整记录'
                : thread.status === 'resolved'
                  ? '已回收'
                  : thread.dueChapter
                    ? '预计第 ' + thread.dueChapter + ' 章回收'
                    : '尚未回收'
            }}
          </p>
          <button
            class="item"
            v-for="(p, i) in thread.points"
            :key="i"
            @click="open({ chapterId: p.chapterId, eventId: p.eventId })"
          >
            第 {{ chapterNo(p.chapterId) }} 章 ·
            {{ p.kind === 'plant' ? '埋设' : p.kind === 'mention' ? '提及' : '回收记录'
            }}{{ p.inactive ? '（已重开）' : '' }}<small>{{ p.note }}</small>
          </button>
        </template>
        <template v-else>
          <h3>{{ current.title || '本章推进' }}</h3>
          <p>{{ current.summary || '暂无概述' }}</p>
          <template v-if="focus.length === 2">
            <h4>双人交集 · 本页</h4>
            <p>共同参与 {{ groups.flatMap((g) => g.shared).length }} 项</p>
            <button class="item" v-for="e in groups.flatMap((g) => g.shared)" :key="e.id" @click="choose(e)">
              第 {{ chapterNo(e.chapterId) }} 章 · {{ e.title }}
            </button>
            <p>
              同章无共同事件 ·
              {{
                groups
                  .filter((g) => g.apart)
                  .map((g) => g.ch.idx)
                  .join('、') || '无'
              }}
            </p>
            <p>关系变化 · {{ groups.flatMap((g) => g.turns).length }} 条</p>
            <button
              v-for="g in groups.filter((g) => g.turns.length)"
              :key="g.ch.id"
              @click="selectChapter(g.ch.id)"
            >
              第 {{ g.ch.idx }} 章
            </button>
          </template>
          <h4>章内顺序 · {{ chapterInfo.events.length }} 项</h4>
          <p v-if="!chapterInfo.events.length">当前仅有章级记录或没有匹配事件。</p>
          <button v-for="(e, i) in chapterInfo.events" :key="e.id" class="item" @click="choose(e)">
            {{ i + 1 }} · {{ e.title }}
            <small
              >{{ label(e) }}
              {{ chapterInfo.events.filter((x) => x.ord === e.ord).length > 1 ? '· 同序' : '' }}
              {{ e.actorIds.map(name).join('、') }}</small
            >
          </button>
          <p v-if="chapterInfo.present.size">
            出场 · {{ Array.from(chapterInfo.present).map(name).join('、') }}
          </p>
          <h4>伏笔 · 本章与逾期</h4>
          <small
            v-if="
              !data.threads.some(
                (t) => t.points?.some((p) => p.chapterId === browse) || t.dueId === browse || overdue(t),
              )
            "
            >暂无相关记录</small
          >
          <button
            v-for="t in data.threads.filter(
              (t) => t.points?.some((p) => p.chapterId === browse) || t.dueId === browse || overdue(t),
            )"
            :key="t.id"
            @click="selectThread(t, browse)"
          >
            ◇ {{ t.title }}{{ overdue(t) ? ' · 逾期' : '' }}
          </button>
          <p>
            <button @click="read">去正文编辑</button
            ><button @click="emit('timeline', browse)">去时间线</button>
          </p>
        </template>
        <template v-if="chapterInfo.turns.length"
          ><h4>本章关系变化</h4>
          <p v-for="(t, i) in chapterInfo.turns" :key="i">
            {{ name(t.fromId) }} → {{ name(t.toId) }} · {{ t.value }}<small>{{ t.note }}</small>
          </p>
        </template>
      </aside>
    </div>
    <SceneStrip
      v-if="structure && data && current && !err"
      :key="mode + browse"
      :revision="data.viewRevision"
      :chapter="browse"
      :through="cut"
      :cause="mode === 'causes'"
      :initial="sceneKey"
      :event="causeKey || selected"
      :dirty="dirty(browse)"
      @scene="sceneKey = $event"
      @version="sceneRevision = $event"
      @read="showSource({ chapterId: $event.chapterId, eventId: $event.id })"
      @jump="jumpScene"
      @text="(start, quote) => emit('read', browse, start, quote)"
      @cause="trackCause"
      @track="causeKey = $event"
    />
    <RelationLens
      @scene="jumpScene"
      v-if="lens && data && current && !err"
      :data="data"
      :chapters="all.slice(0, cut ? indexOf(cut) + 1 : undefined)"
      :preferred="[...focus, ...(event?.actorIds || [])]"
      :browse="browse"
      :saved="saved"
      @chapter="selectChapter"
      @select="selectRelation"
      @event="showSource"
      @edit="editing = $event"
    />
    <RelationEditor
      v-if="editing && data"
      :edit="editing"
      :data="data"
      :browse="browse"
      :cut="cut"
      :chapters="all"
      :lens="lens"
      @close="editing = undefined"
      @done="finishEdit"
    />
    <div v-if="loading" class="loading">正在读取故事画布…</div>
  </section>
</template>
<style scoped>
.story-map {
  position: relative;
  display: flex;
  flex-direction: column;
  container-type: inline-size;
  overflow: hidden !important;
  background: var(--panel);
  font:
    13px/1.55 'Microsoft YaHei',
    sans-serif;
}
.story-map.full {
  position: fixed;
  inset: 0;
  z-index: 85;
  height: 100dvh;
}
.tools,
.filters,
.legend,
footer,
.eyebrow {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  padding: 7px 10px;
  border-bottom: 1px solid var(--line);
}
.legend,
footer {
  color: var(--muted);
  font-size: 11px;
  padding-block: 5px;
  background: #f6f0e6;
}
.tools {
  background: #fffdf8;
}
button,
select,
input {
  font-size: 12px;
  font-family: inherit;
  min-width: 0;
}
button {
  color: var(--ink);
  background: transparent;
  padding: 5px 7px;
  border: 1px solid var(--line);
  border-radius: 6px;
}
button:hover,
button[aria-pressed='true'] {
  background: #eee2d3;
  color: var(--seal);
}
.modes {
  display: flex;
  flex-wrap: wrap;
  background: #f1ebdf;
  border-radius: 7px;
  padding: 3px;
}
.modes button,
.legend button {
  border: 0;
}
.modes button[aria-pressed='true'],
.primary {
  color: white;
  background: var(--seal);
}
.find {
  position: relative;
  flex: 1;
  min-width: 112px;
}
.find input,
select {
  background: #fffdf8;
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 6px;
  width: 100%;
}
select {
  max-width: 145px;
}
.matches {
  position: absolute;
  z-index: 8;
  top: 100%;
  width: max(100%, 190px);
  max-height: 260px;
  overflow: auto;
  box-shadow: var(--shadow);
  background: white;
  padding: 6px;
}
.matches button {
  display: block;
  border: none;
  width: 100%;
  text-align: left;
}
label {
  display: flex;
  align-items: center;
  font-size: 12px;
}
.blocks {
  max-height: 150px;
  overflow: auto;
  padding: 8px;
}
.blocks button {
  margin: 4px;
  text-align: left;
  max-width: 210px;
}
.grow {
  flex: 1;
}
.content {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(235px, 27%);
  flex: 1;
  min-height: 0;
}
.busy {
  pointer-events: none;
  opacity: 0.55;
}
main {
  display: grid;
  grid-template-rows: minmax(0, 1fr) auto;
  min-width: 0;
  min-height: 0;
}
main > *:not(footer) {
  grid-area: 1/1;
}
footer {
  grid-row: 2;
  justify-content: space-between;
  border-top: 1px solid var(--line);
}
aside,
.reader {
  overflow: auto;
  min-height: 0;
  overscroll-behavior: contain;
  padding: 14px;
  overflow-wrap: anywhere;
}
aside {
  border-left: 1px solid var(--line);
  background: #fcf8f1;
}
.eyebrow {
  padding: 0 0 8px;
  justify-content: space-between;
  font-size: 11px;
  color: var(--seal);
}
h3,
.chapter-title {
  font: 600 19px/1.5 serif;
  margin: 9px 0;
}
h4 {
  margin: 14px 0 6px;
  color: #655342;
}
p {
  margin: 8px 0;
}
small {
  display: block;
  color: var(--muted);
  font-size: 11px;
}
.item {
  background: #fffdf9;
  text-align: left;
  width: 100%;
  margin: 3px 0;
  line-height: 1.6;
  padding: 8px 10px;
}
aside button {
  margin: 2px;
}
article {
  padding-bottom: 12px;
  border-bottom: 1px solid var(--line);
}
blockquote {
  margin: 12px 0;
  padding: 10px 12px;
  white-space: pre-wrap;
  background: white;
  border-left: 3px solid #548374;
  font: 15px/1.9 serif;
}
mark {
  background: #f3dca7;
  color: var(--ink);
}
.warn {
  color: #94562c;
}
.empty,
.loading {
  padding: 24px;
}
.loading {
  position: absolute;
  bottom: 0;
  background: var(--panel);
  z-index: 5;
}
@container (max-width:760px) {
  .content {
    grid-template-columns: 100%;
    grid-template-rows: minmax(0, 1fr) minmax(140px, 35%);
  }
  aside {
    border-top: 1px solid var(--line);
    padding: 10px 14px;
  }
  .tools,
  .filters,
  .legend {
    gap: 4px;
    padding: 4px 7px;
  }
}
@container (max-width:480px) {
  .content {
    display: block;
    overflow: auto;
  }
  main {
    height: 360px;
  }
  aside {
    min-height: 220px;
  }
}
</style>
