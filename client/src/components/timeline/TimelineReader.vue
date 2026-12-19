<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { api, type StoryThread } from '../../api'
import { useWorkStore } from '../../stores/work'
import { derived, plan, storyColumns, lineOf, type TimelineEvent } from './story'
import {
  verifiedScenes,
  chapterNodes,
  eventRow,
  verifiedStart,
  type Scene,
  type NodeRow,
} from './chapterNodes'

type Chapter = { id: string; idx: number; title: string; summary: string; events: TimelineEvent[] }
type Row = NodeRow & { chapterId: string; heading?: boolean; group?: string; count?: string }
const props = defineProps<{
  chapters: Chapter[]
  visible: Chapter[]
  matches: (e: TimelineEvent) => boolean
  filtered: boolean
  story: boolean
  chapterId: string
  dirty: (id: string) => boolean
  names: Map<string, string>
  threads: StoryThread[]
  when: (event: TimelineEvent) => string
  ready: boolean
  selected: string
  reading?: { id: string; offset: number; eventId?: string }
}>()
const emit = defineEmits<{
  select: [id: string]
  enter: [id: string, eventId?: string]
  book: []
  open: [id: string, start?: number, quote?: string, resume?: boolean]
  storyboard: [id: string]
  add: [id: string]
  edit: [e: TimelineEvent]
  cite: [e: TimelineEvent]
  move: [e: TimelineEvent]
  clear: []
  threads: []
}>()
const work = useWorkStore()
const root = ref<HTMLElement>()
const side = ref<HTMLElement>()
const list = ref<HTMLElement>()
const wide = ref(false)
const scenes = ref<Scene[]>([])
const sceneError = ref(false)
const retry = ref(0)
const chapterMap = computed(() => new Map(props.chapters.map((c) => [c.id, c])))
const chapter = computed(() => chapterMap.value.get(props.chapterId))
const index = computed(() => props.chapters.findIndex((c) => c.id === props.chapterId))
const bodies = computed<Map<string, string>>((previous) => {
  if (work.midView !== 'timeline' && previous) return previous
  return new Map(work.bundle?.chapters.map((c) => [c.id, c.body || '']))
})
const body = computed(() => bodies.value.get(props.chapterId) || '')
let version = 0
let pendingReading = false
watch(
  [() => props.chapterId, body],
  () => {
    version++
  },
  { flush: 'sync' },
)
const nodes = computed<ReturnType<typeof chapterNodes>>((previous) => {
  if (work.midView !== 'timeline' && previous) return previous
  return chapterNodes(
    props.chapterId,
    body.value,
    chapter.value?.events || [],
    scenes.value,
    props.dirty(props.chapterId),
  )
})
const opened = ref(new Map<string, boolean>())
const chosen = ref('')
const closed = ref(false)
function summary(c: Chapter) {
  const overview = c.summary || c.events.find((e) => e.source === 'confirm')?.summary
  const outline = c.events.find((e) => e.source === 'plan')?.summary
  return [overview, outline && outline !== overview ? '章纲 · ' + outline : ''].filter(Boolean).join('　')
}
const label = (c: Chapter) => '第 ' + c.idx + ' 章　' + (c.title || '未命名章节')
function independent(c: Chapter) {
  return [...new Map(c.events.filter((e) => !derived(e)).map((e) => [e.id, e])).values()]
}
const bookGroups = computed(() => {
  const groups = props.visible.map((c) => {
    const all = independent(c)
    const hits = all.filter(props.matches)
    return { c, all, hits }
  })
  if (!props.story) return groups
  return groups
    .map((g) => ({ ...g, hits: g.hits.filter((e) => e.timing.start == null) }))
    .filter((g) => g.hits.length || (!g.all.length && !props.filtered))
})
const timed = computed(() =>
  props.story
    ? storyColumns(
        props.visible.flatMap((c) =>
          independent(c).filter((e) => props.matches(e) && e.timing.start != null),
        ),
      )
    : [],
)
const rows = computed<Row[]>(() => {
  const out: Row[] = []
  if (chapter.value) {
    for (const section of nodes.value.sections) {
      for (const r of section.rows) {
        if (props.filtered && (!r.event || !props.matches(r.event))) continue
        out.push({
          ...r,
          key: r.event || r.scene ? r.key : r.key + ':' + version,
          chapterId: props.chapterId,
          group: section.title,
        })
      }
    }
    return out
  }
  for (const col of timed.value) {
    const group = col.title + (col.events.length > 1 ? ' · 重叠，先后未定' : '')
    for (const e of col.events) out.push({ ...eventRow(e), chapterId: e.chapterId, group })
  }
  for (const { c, all, hits } of bookGroups.value) {
    const plans = hits.filter(plan).length
    const key = 'chapter:' + c.id
    const count = props.filtered
      ? hits.length + ' / ' + all.length + ' 项'
      : hits.length - plans + ' 件事' + (plans ? ' · ' + plans + ' 项计划' : '')
    out.push({
      key,
      title: label(c),
      text: summary(c),
      chapterId: c.id,
      heading: true,
      count,
      group: props.story && c === bookGroups.value[0]?.c ? '待定位 · 按来源章' : '',
    })
    if (
      props.filtered ||
      (opened.value.get(key) ?? (c.id === work.chapter?.id || bookGroups.value.length <= 2))
    )
      for (const e of hits) out.push({ ...eventRow(e), chapterId: c.id })
  }
  return out
})
function preferred(id: string) {
  const local = rows.value.filter((r) => r.chapterId === id)
  return (
    local.find((r) => r.event && !plan(r.event) && (!props.chapterId || r.start != null)) ||
    local.find((r) => !r.heading) ||
    local[0] ||
    rows.value[0]
  )
}
watch(
  () => props.story,
  () => {
    if (props.chapterId) return
    const e = props.chapters.flatMap((c) => c.events).find((e) => e.id === chosen.value)
    if (e) {
      chosen.value = e.id
      opened.value.set('chapter:' + e.chapterId, true)
      reveal()
    }
  },
  { flush: 'sync' },
)
const active = computed(() =>
  closed.value
    ? undefined
    : rows.value.find((r) => r.key === chosen.value) || preferred(props.chapterId || work.chapter?.id || ''),
)
const event = computed(() => active.value?.event)
const current = computed(() => chapterMap.value.get(active.value?.chapterId || ''))
const position = computed(() => {
  const r = active.value
  if (!r?.event || props.chapterId) return r?.start
  return verifiedStart(r.event, Array.from(bodies.value.get(r.chapterId) || ''), props.dirty(r.chapterId))
})
watch(
  [
    () => work.bundle?.id,
    () => props.chapterId || event.value?.chapterId,
    () => work.midView,
    retry,
    () => work.bundle,
  ],
  async ([wid, id, view], _, onCleanup) => {
    let current = true
    onCleanup(() => {
      current = false
    })
    if (!wid || !id || view !== 'timeline') return
    scenes.value = []
    sceneError.value = false
    try {
      const res = await api.get<{ items: Scene[]; stale?: boolean }>(
        '/api/v1/works/' + wid + '/scenes?verifyRanges=1&chapterId=' + encodeURIComponent(id),
      )
      if (current)
        scenes.value = (res.items || []).map((s) => (res.stale ? { ...s, verifiedText: undefined } : s))
    } catch {
      if (current) sceneError.value = true
    }
  },
  { immediate: true },
)

const bookScene = computed(() => {
  const id = event.value?.chapterId
  const start = position.value
  if (!id || props.chapterId || start == null) return
  const { ranges } = verifiedScenes(id, Array.from(bodies.value.get(id) || ''), scenes.value, props.dirty(id))
  return ranges.find((s) => s.bodyStart <= start && s.bodyEnd > start)
})
const related = computed(() =>
  props.threads.filter((t) =>
    t.points?.some(
      (p) => !p.inactive && (event.value ? p.eventId === event.value.id : p.chapterId === current.value?.id),
    ),
  ),
)
const readingKey = computed(() => {
  if (!props.reading || props.reading.id !== props.chapterId) return
  const { offset, eventId } = props.reading
  let previous: Row | undefined
  for (const r of rows.value) {
    if (r.start == null) continue
    if (r.key === eventId) return r.key
    if (r.start <= offset) previous = r
  }
  return previous?.key
})
function pick(r?: Row) {
  closed.value = !r
  chosen.value = r?.key || ''
  emit('select', r?.event?.id || '')
  if (side.value) side.value.scrollTop = 0
}
function reveal(focus = false) {
  void nextTick(() => {
    const target = list.value?.querySelector<HTMLElement>('.picked')
    if (focus) target?.focus({ preventScroll: true })
    target?.scrollIntoView({ block: 'nearest' })
  })
}
function locate(id: string, eventId = '', reading = false) {
  const c = chapterMap.value.get(id)
  pendingReading = reading && !props.ready
  if (!props.chapterId && c) opened.value.set('chapter:' + id, true)
  const key = eventId || (reading && readingKey.value)
  const row = rows.value.find((r) => r.key === key) || preferred(id)
  if (row) pick(row)
  reveal()
}
watch(
  () => props.ready,
  (ready) => {
    if (ready && pendingReading && props.reading) locate(props.chapterId, '', true)
  },
)
defineExpose({ locate })
function closeDetail() {
  list.value?.querySelector<HTMLElement>('.picked')?.focus({ preventScroll: true })
  pick()
}
function toggle(r: Row) {
  pendingReading = false
  if (r.heading && !props.filtered) {
    const open = rows.value.some((x) => !x.heading && !x.group && x.chapterId === r.chapterId)
    opened.value.set(r.key, !open)
  }
  pick(r)
}
function step(n: number) {
  const r = rows.value[rows.value.indexOf(active.value!) + n]
  if (r) {
    pendingReading = false
    pick(r)
    reveal(true)
  }
}
let bookTop = 0,
  bookKey = ''
watch(
  () => props.chapterId,
  (id, old) => {
    if (!old) {
      bookTop = list.value?.scrollTop || 0
      bookKey = chosen.value
    }
    closed.value = false
    chosen.value = id ? props.selected : bookKey
    void nextTick(() => {
      if (!id && list.value) {
        list.value.scrollTop = bookTop
        emit('select', active.value?.event?.id || '')
      } else locate(id, props.selected, props.reading?.id === id)
    })
  },
)
let observer: ResizeObserver
onMounted(() => {
  observer = new ResizeObserver(([entry]) => {
    if (entry.contentRect.width) wide.value = entry.contentRect.width >= 880
  })
  observer.observe(root.value!)
  if (props.chapterId || props.selected) locate(props.chapterId, props.selected, !!props.reading)
})
onUnmounted(() => observer?.disconnect())
</script>
<template>
  <div ref="root" class="reader">
    <div v-if="chapter" class="bar">
      <button class="ghost" @click="emit('book')">← 返回全书</button>
      <button class="ghost" :disabled="index <= 0" @click="emit('enter', chapters[index - 1].id)">
        上一章
      </button>
      <select
        :value="chapterId"
        aria-label="浏览章节"
        @change="emit('enter', ($event.target as HTMLSelectElement).value)"
      >
        <option v-for="c in chapters" :key="c.id" :value="c.id">{{ label(c) }}</option>
      </select>
      <button
        class="ghost"
        :disabled="index >= chapters.length - 1"
        @click="emit('enter', chapters[index + 1].id)"
      >
        下一章
      </button>
      <button
        v-if="reading?.id === chapterId"
        class="ghost"
        @click="emit('open', chapterId, reading.offset, undefined, true)"
      >
        返回阅读位置
      </button>
    </div>
    <div v-if="chapter" class="note">
      <button v-if="!nodes.bound && body.trim()" class="ghost" @click="emit('open', chapterId)">
        从正文标记事件
      </button>
      <details v-if="summary(chapter)">
        <summary class="excerpt">▸ 章概述 · {{ summary(chapter) }}</summary>
        <p>{{ summary(chapter) }}</p>
      </details>
      已关联 {{ nodes.bound }} · 待重绑 {{ nodes.stale }} · 未关联 {{ nodes.loose - nodes.plans }} · 计划
      {{ nodes.plans }}
      <span v-if="dirty(chapterId)"> · 使用未保存正文，保存后可核对证据</span>
      <span v-if="sceneError"> · 场景加载失败 <button class="ghost" @click="retry++">重试</button></span>
    </div>
    <div v-else-if="story && !timed.length && rows.length" class="note">
      未填写故事时间，先按正文查看。选中事件可补时间。
    </div>
    <div class="panes" :class="{ split: wide && active }">
      <aside ref="side" v-show="wide && active" aria-label="选中项详情"></aside>
      <div ref="list" class="list" @keydown.esc.stop="closeDetail">
        <div v-if="!rows.length" class="empty">
          <template v-if="filtered">暂无匹配内容。<button @click="emit('clear')">清空筛选</button></template>
          <template v-else-if="chapter">
            <p>{{ summary(chapter) ? '已有章概述，尚无正文或独立事件。' : '本章尚无内容。' }}</p>
            <button @click="emit('open', chapterId)">开始写正文</button>
            <button class="ghost" :disabled="!ready" @click="emit('add', chapterId)">新建计划</button>
          </template>
          <template v-else>还没有章节。先写或导入一章。</template>
        </div>
        <template v-for="(r, i) in rows" :key="r.key">
          <h4 v-if="r.group && r.group !== rows[i - 1]?.group">{{ r.group }}</h4>
          <div class="line" :class="{ heading: r.heading }">
            <button
              class="row ghost"
              :class="{ picked: r === active }"
              :aria-pressed="r === active"
              @click="toggle(r)"
              @keydown.down.prevent="step(1)"
              @keydown.up.prevent="step(-1)"
            >
              <span class="mark">{{
                r.heading
                  ? rows[i + 1]?.event && !rows[i + 1].group
                    ? '▾'
                    : '▸'
                  : r.scene || (r.event && plan(r.event))
                    ? '○'
                    : r.event
                      ? '●'
                      : '┊'
              }}</span>
              <span class="copy">
                <small v-if="r.start != null"
                  >{{ Math.floor((100 * r.start) / nodes.length) }}% · {{ r.event ? '正文位置' : '段落定位'
                  }}{{
                    r.key === readingKey && reading
                      ? ' · 正在读 ' + Math.floor((100 * reading.offset) / nodes.length) + '%'
                      : ''
                  }}{{ r.cross ? ' · 跨场景' : '' }}</small
                >
                <strong>{{ r.title }}</strong>
                <span v-if="r.heading" class="excerpt">{{ r.text || '暂无概述' }}</span>
                <small v-if="r.event"
                  >{{ story ? '第 ' + r.event.idx + ' 章 · ' : '' }}{{ plan(r.event) ? '计划 · ' : ''
                  }}{{ [lineOf(r.event), ...(r.event.story.cross || [])].join(' / ') }} ·
                  {{ r.event.place || when(r.event) }}</small
                >
              </span>
              <small v-if="r.count">{{ r.count }}</small>
            </button>
            <button v-if="r.heading" class="ghost enter" @click="emit('enter', r.chapterId)">
              进入本章 →
            </button>
          </div>
          <Teleport v-if="r === active && side" :disabled="!wide" :to="side">
            <section class="inspect" @keydown.esc.stop="closeDetail">
              <div class="actions">
                <small
                  >{{ current && label(current)
                  }}{{
                    chapter && r.group ? ' / ' + r.group : bookScene ? ' / 场景 · ' + bookScene.title : ''
                  }}</small
                >
                <button class="ghost" aria-label="关闭详情" @click="closeDetail">×</button>
              </div>
              <h3 v-if="!r.heading">{{ r.title }}</h3>
              <template v-if="event">
                <small>{{
                  [when(event), event.place, ...(event.actorIds || []).map((id) => names.get(id))]
                    .filter(Boolean)
                    .join(' · ')
                }}</small>
                <p v-if="event.summary && event.summary !== event.title">{{ event.summary }}</p>
                <p v-if="event.story.evidence && position == null">
                  待重绑 · 原文已变化或尚未保存，需重新核对。
                </p>
                <blockquote v-if="event.story.evidence">{{ event.story.evidence.quote }}</blockquote>
                <p v-if="event.story.cause">起因　{{ event.story.cause }}</p>
                <p v-if="event.story.result">结果　{{ event.story.result }}</p>
                <p v-for="(fact, j) in event.story.facts" :key="j">
                  {{ names.get(fact.characterId) }} · {{ fact.field }} {{ fact.subject }}　{{ fact.value }}
                </p>
              </template>
              <p v-else>
                {{ r.text || (r.heading ? '从正文标记事件，或先为本章添加计划。' : '尚无场景说明') }}
              </p>
              <button v-for="t in related" :key="t.id" class="ghost" @click="emit('threads')">
                伏笔 · {{ t.title }}
              </button>
              <div class="actions bottom">
                <button
                  v-if="position != null"
                  @click="emit('open', r.chapterId, position, event?.story.evidence?.quote)"
                >
                  回到这段正文
                </button>
                <button v-else-if="r.scene" @click="emit('storyboard', r.chapterId)">进入故事板</button>
                <button v-else @click="emit('open', r.chapterId)">
                  {{
                    !bodies.get(r.chapterId)?.trim()
                      ? '开始写正文'
                      : r.heading
                        ? '从正文标记事件'
                        : '打开章节'
                  }}
                </button>
                <button v-if="!chapter" class="ghost" @click="emit('enter', r.chapterId, event?.id)">
                  进入本章
                </button>
                <template v-if="event">
                  <button class="ghost" :disabled="!ready" @click="emit('edit', event)">
                    编辑{{ !plan(event) && position == null ? ' · 关联原文' : ''
                    }}{{ event.timing.start == null ? ' · 补时间' : '' }}
                  </button>
                  <button class="ghost" @click="emit('cite', event)">引用</button>
                  <button
                    v-if="!chapter && plan(event)"
                    class="ghost"
                    :disabled="!ready"
                    @click="emit('move', event)"
                  >
                    移动
                  </button>
                </template>
                <button v-else class="ghost" :disabled="!ready" @click="emit('add', r.chapterId)">
                  新建计划
                </button>
              </div>
              <div class="actions bottom">
                <button class="ghost" :disabled="!i" @click="step(-1)">↑ 上一项</button>
                <button class="ghost" :disabled="i === rows.length - 1" @click="step(1)">↓ 下一项</button>
              </div>
            </section>
          </Teleport>
        </template>
      </div>
    </div>
  </div>
</template>
<style scoped>
.reader {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.panes {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  flex: 1;
  min-height: 0;
}
.split {
  grid-template-columns: minmax(0, 1fr) clamp(320px, 40%, 440px);
  gap: 16px;
}
aside {
  grid-area: 1/2;
  background: var(--paper);
  border-left: 1px solid var(--line);
}
.list,
aside {
  overflow: auto;
  min-width: 0;
  scroll-padding: 12px;
}
.list {
  grid-area: 1/1;
  padding: 10px 14px 32px;
}
.line,
.bar,
.actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.bar,
.note {
  padding: 8px 14px;
  border-bottom: 1px solid var(--line);
}
.note {
  max-height: 22%;
  overflow: auto;
}
summary {
  cursor: pointer;
}
.note,
small,
.excerpt {
  color: var(--muted);
  font-size: 12px;
}
button,
select {
  font: inherit;
  font-size: 12px;
  padding: 5px 9px;
  max-width: 100%;
}
select {
  min-width: 0;
  flex: 1;
}
.row.ghost {
  flex: 1 1 190px;
  display: flex;
  gap: 10px;
  align-items: baseline;
  min-width: 0;
  text-align: left;
  padding: 10px;
  border: 1px solid transparent;
  font-size: 14px;
}
.heading {
  margin-top: 6px;
  border-bottom: 1px solid var(--line);
}
.heading strong {
  font-size: 15px;
}
.copy,
.actions small {
  flex: 1;
  min-width: 0;
}
.copy > * {
  display: block;
}
.excerpt {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.mark,
.enter.ghost,
h4 {
  color: var(--seal);
}
.row.ghost.picked {
  background: var(--chip);
  border-color: var(--line);
  box-shadow: inset 3px 0 var(--seal);
}
.line:not(.heading) {
  margin-left: 14px;
  border-left: 1px solid var(--line);
  padding-left: 6px;
}
h4 {
  margin: 12px 0 4px;
}
.inspect {
  padding: 16px;
  background: var(--paper);
  border-radius: 8px;
}
.inspect p,
blockquote {
  white-space: pre-wrap;
  line-height: 1.8;
}
blockquote {
  margin: 12px 0;
  padding: 12px;
  border-left: 3px solid var(--seal-soft);
  background: var(--panel);
}
.bottom {
  margin-top: 14px;
}
.empty {
  text-align: center;
  padding: 36px 10px;
}
</style>
