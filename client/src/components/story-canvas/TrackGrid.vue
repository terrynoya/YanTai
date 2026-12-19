<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import type { Projection, Beat, Track } from './projection'
import { joins, planned, projectChapter } from './projection'
import type { StoryThread } from '../../api'

const props = defineProps<{
  data: Projection
  people: Track[]
  focus: string[]
  chapter: string
  selected: string
  threads: StoryThread[]
  width: number
  expanded: string
}>()
const emit = defineEmits<{
  choose: [beat: Beat]
  browse: [id: string]
  focus: [id: string]
  more: [id: string]
  thread: [t: StoryThread, ch: string]
}>()
const root = ref<HTMLDivElement>()
const top = ref(0),
  left = ref(0),
  height = ref(700),
  span = ref(1100)
const nameWidth = 104,
  rowHeight = 68,
  head = 95
const rows = computed(() => props.people)
const first = computed(() => Math.max(0, Math.floor((top.value - head) / rowHeight) - 2))
const visible = computed(() =>
  rows.value.slice(first.value, first.value + Math.ceil(height.value / rowHeight) + 5),
)
const columns = computed(() => {
  let offset = nameWidth
  return props.data.chapters.map((ch) => {
    const c = projectChapter(props.data, ch, props.focus)
    const width = props.width + (props.expanded === ch.id ? 90 : 0)
    const x = offset
    offset += width
    const edges = joins(c.events, rows.value).filter((edge) =>
      props.selected ? edge.e.id === props.selected : edge.lane < 3,
    )
    const numbers = new Map(c.events.map((e, i) => [e.id, i + 1]))
    const slots = new Map(edges.map((e) => [e.e.id, e.lane]))
    return { ...c, x, width, edges, slots, numbers }
  })
})
const rendered = computed(() =>
  columns.value.filter(
    (c) => c.x + c.width >= left.value - props.width && c.x < left.value + span.value + props.width,
  ),
)
const total = computed(() => {
  const last = columns.value.at(-1)
  return last ? last.x + last.width : 0
})
const bodyHeight = computed(() => rows.value.length * rowHeight)
function scroll() {
  if (!root.value?.clientWidth) return
  const el = root.value
  left.value = el.scrollLeft
  top.value = el.scrollTop
  span.value = el.clientWidth
  height.value = el.clientHeight
}
let resize: ResizeObserver
onMounted(() => {
  resize = new ResizeObserver(scroll)
  resize.observe(root.value!)
  scroll()
})
onUnmounted(() => resize?.disconnect())
async function locate(id: string, person?: string) {
  await nextTick()
  const col = columns.value.find((c) => c.ch.id === id)
  const el = root.value
  if (!col || !el) return
  if (col.x < el.scrollLeft + nameWidth || col.x + col.width > el.scrollLeft + el.clientWidth)
    el.scrollLeft = col.x - nameWidth - Math.max(0, (el.clientWidth - nameWidth - col.width) / 2)
  if (person !== undefined) {
    const i = rows.value.findIndex((r) => r.id === person)
    if (i >= 0) el.scrollTop = Math.max(0, rowHeight * i - 60)
  }
  scroll()
}
defineExpose({ locate })
watch(
  () => props.width,
  () => locate(props.chapter),
)
watch(
  () => props.focus,
  () => {
    if (root.value) root.value.scrollTop = 0
  },
)
let drag: { x: number; y: number; left: number; top: number } | undefined
function down(e: PointerEvent) {
  if (e.pointerType === 'touch' || (e.target as Element).closest('button')) return
  const el = root.value!
  drag = { x: e.clientX, y: e.clientY, left: el.scrollLeft, top: el.scrollTop }
  el.setPointerCapture(e.pointerId)
}
function move(e: PointerEvent) {
  if (!drag || !root.value) return
  root.value.scrollTo(drag.left + drag.x - e.clientX, drag.top + drag.y - e.clientY)
}
function key(e: KeyboardEvent) {
  if (!['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(e.key)) return
  const el = (e.target as HTMLElement).closest<HTMLElement>('[data-row]')
  if (!el) {
    if (e.target === root.value) {
      e.preventDefault()
      root.value?.querySelector<HTMLButtonElement>('.chapter')?.focus()
    }
    return
  }
  e.preventDefault()
  const x = Number(el.dataset.col),
    y = Number(el.dataset.row)
  const dx = e.key === 'ArrowLeft' ? -1 : e.key === 'ArrowRight' ? 1 : 0
  const dy = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0
  for (
    let i = x + dx, j = y + dy;
    i >= -1 && i < columns.value.length && j >= -1 && j < rows.value.length;
    i += dx, j += dy
  ) {
    const col = columns.value[i],
      p = rows.value[j]
    if (!p && !col) continue
    if (col && p && !col.byPerson.has(p.id) && !col.present.has(p.id)) continue
    void locate(col?.ch.id ?? props.chapter, p?.id).then(() =>
      nextTick(() => root.value?.querySelector<HTMLElement>(`[data-row="${j}"][data-col="${i}"]`)?.focus()),
    )
    return
  }
}
function continues(t: StoryThread, idx: number) {
  const resolved = t.points?.find((p) => p.kind === 'resolve' && !p.inactive)
  const end = resolved ? props.data.chapters.find((c) => c.id === resolved.chapterId)?.idx : undefined
  return idx >= t.plantedChapter && (end == null || idx <= end)
}
function point(t: StoryThread, id: string) {
  const p = t.points?.filter((p) => p.chapterId === id && !p.inactive).at(-1)
  if (p) return { plant: '埋下', mention: '提及', resolve: '回收' }[p.kind]
  if (t.dueId === id && t.status === 'open') return '预计回收'
  return ''
}
function ordered(events: Beat[], slots: Map<string, number>) {
  return [...events].sort(
    (a, b) =>
      Number(b.id === props.selected) - Number(a.id === props.selected) ||
      (slots.get(a.id) ?? 99) - (slots.get(b.id) ?? 99),
  )
}
</script>

<template>
  <div
    ref="root"
    class="sheet"
    tabindex="0"
    aria-label="人物故事线，拖动空白平移"
    @scroll="scroll"
    @pointerdown="down"
    @pointermove="move"
    @lostpointercapture="drag = undefined"
    @keydown="key"
  >
    <div class="surface" :style="{ width: total + 'px' }">
      <div class="head">
        <b class="corner">人物 / 章节<small>点击姓名聚焦</small></b>
        <button
          v-for="c in rendered"
          :key="c.ch.id"
          :data-col="columns.indexOf(c)"
          data-row="-1"
          class="chapter"
          :class="{ active: c.ch.id === chapter }"
          :style="{ left: c.x + 'px', width: c.width + 'px' }"
          @click="emit('browse', c.ch.id)"
        >
          <small
            >第 {{ c.ch.idx }} 章 <span>{{ c.events.length ? c.events.length + ' 项' : '章级' }}</span></small
          >
          <strong>{{ c.ch.title || '未命名' }}</strong
          ><span>{{ c.ch.summary || '暂无概述' }}</span>
        </button>
      </div>
      <div class="tracks" :style="{ height: bodyHeight + 'px' }">
        <div
          v-for="c in rendered"
          :key="c.ch.id"
          class="column"
          :class="{ here: c.ch.id === chapter }"
          :style="{ left: c.x + 'px', width: c.width + 'px' }"
        >
          <svg width="100%" :height="bodyHeight" aria-hidden="true">
            <template v-for="(r, i) in visible" :key="r.id">
              <line
                v-if="c.byPerson.has(r.id)"
                x1="0"
                x2="100%"
                :y1="(first + i) * rowHeight + 34"
                :y2="(first + i) * rowHeight + 34"
                stroke="#d1bfab"
                stroke-width="2"
              />
            </template>
            <g
              v-for="edge in c.edges"
              :key="edge.e.id"
              :opacity="selected && selected !== edge.e.id ? 0.25 : 1"
            >
              <line
                :x1="12 + (edge.e.id === selected ? 0 : edge.lane) * 8"
                :x2="12 + (edge.e.id === selected ? 0 : edge.lane) * 8"
                :y1="edge.top * rowHeight + 34"
                :y2="edge.bottom * rowHeight + 34"
                :stroke-dasharray="planned(edge.e) ? '4 3' : undefined"
                :stroke="edge.e.id === selected ? '#993a28' : '#438379'"
                stroke-width="2"
              />
              <circle
                v-for="id in edge.e.actorIds.filter((id) => rows.some((p) => p.id === id))"
                :key="id"
                :cx="12 + (edge.e.id === selected ? 0 : edge.lane) * 8"
                :cy="rows.findIndex((p) => p.id === id) * rowHeight + 34"
                r="4"
                :fill="edge.e.id === selected ? '#993a28' : '#36766c'"
              />
            </g>
          </svg>
          <div
            v-for="(r, i) in visible"
            :key="r.id"
            class="cell"
            :style="{ top: (first + i) * rowHeight + 'px' }"
          >
            <template v-if="c.byPerson.has(r.id)">
              <button
                v-for="e in ordered(c.byPerson.get(r.id)!, c.slots).slice(0, 2)"
                :key="e.id"
                :data-row="first + i"
                :data-col="columns.indexOf(c)"
                :title="e.title"
                :aria-label="r.name + ' · ' + e.title"
                class="node"
                :class="{
                  chosen: e.id === selected,
                  plan: planned(e),
                  mention: r.id && !e.actorIds.includes(r.id),
                }"
                @click="emit('choose', e)"
              >
                <template v-if="r.id && !e.actorIds.includes(r.id)">○ 提及 · {{ e.title }}</template>
                <template v-else-if="e.actorIds.length > 1">
                  {{ planned(e) ? '计划' : '●' }} {{ c.numbers.get(e.id) }} ·
                  {{
                    rows.find((x) => e.actorIds.includes(x.id))?.id === r.id ? e.title : '共同参与'
                  }}</template
                >
                <template v-else>{{ planned(e) ? '计划' : r.id ? '●' : '事件' }} {{ e.title }}</template>
              </button>
              <button v-if="c.byPerson.get(r.id)!.length > 2" class="more" @click="emit('more', c.ch.id)">
                另 {{ c.byPerson.get(r.id)!.length - 2 }} 项
              </button>
            </template>
            <button
              v-else-if="c.present.has(r.id)"
              :data-col="columns.indexOf(c)"
              :data-row="first + i"
              class="appearance"
              @click="emit('more', c.ch.id)"
            >
              章内出场
            </button>
          </div>
        </div>
        <div class="names">
          <button
            v-for="(r, i) in visible"
            :key="r.id"
            :data-row="first + i"
            data-col="-1"
            :disabled="!r.id"
            :aria-pressed="focus.includes(r.id)"
            :style="{ top: (first + i) * rowHeight + 'px' }"
            :title="r.name"
            @click="emit('focus', r.id)"
          >
            <i>{{ r.name.slice(0, 1) }}</i
            >{{ r.name }}
          </button>
        </div>
      </div>
      <div v-for="t in threads" :key="t.id" class="thread">
        <button class="thread-name" :title="t.title" @click="emit('thread', t, t.plantId || chapter)">
          ◇ {{ t.title }}
        </button>
        <div
          v-for="c in rendered"
          :key="c.ch.id"
          class="thread-cell"
          :style="{ left: c.x + 'px', width: c.width + 'px' }"
        >
          <span v-if="continues(t, c.ch.idx)" class="continuation" />
          <button v-if="point(t, c.ch.id)" @click="emit('thread', t, c.ch.id)">
            ◇ {{ point(t, c.ch.id) }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
<style scoped>
.sheet {
  overflow: auto;
  position: relative;
  min-height: 0;
  background: #fffdf8;
  scrollbar-color: #cbbda9 transparent;
  overscroll-behavior: contain;
}
.surface {
  min-width: 100%;
  position: relative;
  cursor: grab;
  user-select: none;
}
button {
  background: transparent;
  color: var(--ink);
  padding: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
}
.head,
.thread,
.tracks {
  position: relative;
}
.head {
  position: sticky;
  top: 0;
  z-index: 4;
  height: 95px;
  background: #f8f4ea;
  border-bottom: 1px solid var(--line);
}
.corner,
.names,
.thread-name {
  display: block;
  position: sticky;
  left: 0;
  z-index: 2;
  width: 104px;
  height: 100%;
  background: #f8f4ec;
  border-right: 1px solid var(--line);
}
.corner {
  padding: 25px 10px 0;
  color: var(--ink);
  font-size: 13px;
}
.corner small {
  display: block;
  color: var(--muted);
  font-weight: 400;
  margin-top: 6px;
}
.chapter,
.column,
.thread-cell {
  position: absolute;
  top: 0;
  height: 100%;
  border-right: 1px solid var(--line);
  border-radius: 0;
}
.chapter {
  text-align: left;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.chapter small {
  width: 100%;
  color: var(--seal);
  letter-spacing: 1px;
  font-size: 11px;
}
.chapter small span {
  float: right;
  letter-spacing: 0;
  color: var(--muted);
}
.chapter strong {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 14px;
}
.chapter > span {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  white-space: normal;
  overflow: hidden;
  font-size: 11px;
  line-height: 16px;
  color: var(--muted);
}
.chapter.active {
  background: #f2e2d4;
  box-shadow: inset 0 3px var(--seal);
}
.column.here {
  background: #fdf6ee;
}
.column svg {
  pointer-events: none;
}
.names button,
.cell {
  position: absolute;
  left: 0;
  right: 0;
  height: 68px;
  border-bottom: 1px solid #eee6da;
  border-radius: 0;
}
.names button {
  text-align: left;
  padding: 0 7px;
  width: 100%;
}
.names button[aria-pressed='true'] {
  background: #dcece4;
  color: #20594c;
}
.names i {
  display: inline-grid;
  place-items: center;
  border: 1px solid #d2dfd6;
  border-radius: 50%;
  height: 23px;
  width: 23px;
  background: #e4eee6;
  color: #306253;
  font: 600 12px serif;
  margin-right: 5px;
}
.cell {
  display: flex;
  flex-direction: column;
  align-items: start;
  justify-content: center;
  gap: 3px;
  padding: 0 8px 0 32px;
}
.node,
.appearance {
  max-width: 100%;
  border-radius: 6px;
  padding: 4px 7px;
  background: #e1eee8;
  color: #255e50;
  border: 1px solid #c1dcd1;
  line-height: 15px;
}
.mention,
.appearance {
  background: #f2efe9;
  color: #6a655e;
  border-color: #e7e0d6;
}
.plan {
  background: #fff9e9;
  border: 1px dashed #b99c65;
  color: #86581a;
}
.chosen {
  background: #8b3a2a;
  color: white;
  border-color: #8b3a2a;
}
.more {
  position: absolute;
  right: 2px;
  bottom: 0;
  font-size: 10px;
  color: var(--seal);
  background: #fffdf8;
}
.thread {
  height: 46px;
  background: #fbf6eb;
  border-bottom: 1px solid var(--line);
}
.thread-name,
.thread-cell button {
  color: #825922;
  font-size: 12px;
}
.thread-name {
  padding: 0 7px;
  text-align: left;
  border-radius: 0;
}
.thread-cell {
  display: grid;
  place-items: center;
}
.continuation {
  position: absolute;
  width: 100%;
  border-top: 1px dashed #c99b56;
}
.thread-cell button {
  position: relative;
  background: #f8ecd1;
  padding: 4px 8px;
}
button:hover,
button:focus-visible {
  box-shadow: inset 0 0 0 1.5px var(--seal);
}
</style>
