<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { api, type StoryThread, type ThreadPoint } from '../../api'
import { useWorkStore } from '../../stores/work'
import { plan, type TimelineEvent } from './story'

const props = defineProps<{
  threads: StoryThread[]
  events: TimelineEvent[]
  chapters: { id: string; idx: number; title: string }[]
}>()
const emit = defineEmits<{ reload: []; reset: []; edit: [e: TimelineEvent]; open: [id: string] }>()
const work = useWorkStore()
const archived = ref(false)
const busy = ref(false)
const error = ref('')
const title = ref('')
const note = ref('')
const target = ref('')
const chapter = ref(work.chapter?.id || '')
const event = ref('')
const due = ref((work.chapter?.idx || 0) + 2)
const board = ref<HTMLElement>()
const choices = computed(() => props.events.filter((e) => e.chapterId === chapter.value && !plan(e)))
const idx = (id: string) => work.bundle?.chapters.find((c) => c.id === id)?.idx || 0
watch(chapter, () => {
  event.value = ''
  due.value = idx(chapter.value) + 2
})
watch(
  () => work.chapterId,
  (id) => {
    chapter.value = id
    void focusCurrent()
  },
)
watch(archived, () => {
  target.value = ''
  error.value = ''
})
const list = computed(() =>
  props.threads
    .filter((t) => (t.status === 'resolved') === archived.value)
    .sort((a, b) => a.plantedChapter - b.plantedChapter),
)
const chosen = computed(() => list.value.find((t) => t.id === target.value))
function points(t: StoryThread) {
  const items = (t.points || [])
    .map((p, index) => ({ ...p, index, n: idx(p.chapterId) }))
    .filter((p) => !p.inactive)
  if (!items.some((p) => p.kind === 'plant'))
    items.push({ index: -1, kind: 'plant', chapterId: t.plantId || '', n: t.plantedChapter })
  return items.sort((a, b) => a.n - b.n)
}
const tracks = computed(() =>
  list.value.map((t) => {
    const pts = points(t)
    const actual = pts.find((p) => p.kind === 'resolve')
    const outside = pts.filter((p) => !props.chapters.some((c) => c.idx === p.n))
    const end = Math.max(t.plantedChapter, actual?.n || t.dueChapter || 0, ...pts.map((p) => p.n))
    return { t, pts, actual, outside, end }
  }),
)
function status(t: StoryThread) {
  if (t.status === 'resolved') return '已回收'
  const now = work.chapter?.idx || 0
  if (!t.dueChapter) return '未定回收章'
  return t.dueChapter === now ? '本章到期' : t.dueChapter < now ? '已逾期' : '第' + t.dueChapter + '章预计回收'
}
function inspect(p: ThreadPoint) {
  const linked = props.events.find((e) => e.id === p.eventId)
  if (linked) emit('edit', linked)
  else if (p.chapterId) emit('open', p.chapterId)
}
const label = (p: ThreadPoint) => ({ plant: '◆ 埋设', mention: '◇ 提及', resolve: '● 回收' })[p.kind]
async function focusCurrent() {
  await nextTick()
  const cell = board.value?.querySelector<HTMLElement>('.now')
  if (cell && board.value) board.value.scrollLeft = cell.offsetLeft - 170
}
defineExpose({ focusCurrent })
watch(() => props.chapters, focusCurrent, { immediate: true })
async function detach(t: StoryThread, p: ThreadPoint & { index: number }) {
  if (busy.value || !window.confirm('解除该节点的事件关联？章节和伏笔记录会保留。')) return
  busy.value = true
  error.value = ''
  try {
    await api.post('/api/v1/threads/' + t.id + '/detach', {
      eventId: p.eventId,
      index: p.index,
      version: t.version,
    })
    emit('reload')
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
async function change(action: string, t?: StoryThread) {
  if (busy.value || !work.bundle) return
  busy.value = true
  error.value = ''
  try {
    const point = { chapterId: chapter.value, eventId: event.value, note: note.value }
    if (!t) {
      await api.post('/api/v1/works/' + work.bundle.id + '/threads', {
        ...point,
        title: title.value,
        dueChapter: due.value,
      })
      title.value = ''
    } else {
      await api.post('/api/v1/threads/' + t.id + '/' + action, { ...point, version: t.version, by: 1 })
      if (action === 'resolve' || action === 'reopen') target.value = ''
    }
    note.value = ''
    event.value = ''
    emit('reload')
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="panel">
    <div class="bar">
      <button :class="{ ghost: archived }" @click="archived = false">
        未收 {{ threads.filter((t) => t.status !== 'resolved').length }}
      </button>
      <button :class="{ ghost: !archived }" @click="archived = true">
        已回收 {{ threads.filter((t) => t.status === 'resolved').length }}
      </button>
      <small>◆ 埋设　◇ 提及　▽ 预计　● 回收</small>
    </div>
    <form v-if="!archived" @submit.prevent="change(chosen ? 'mention' : 'create', chosen)">
      <select v-model="target" aria-label="选择伏笔">
        <option value="">＋ 新伏笔</option>
        <option v-for="t in list" :key="t.id" :value="t.id">{{ t.title }}</option>
      </select>
      <input v-if="!chosen" v-model.trim="title" placeholder="伏笔名称" required />
      <select v-model="chapter" aria-label="节点章节" required>
        <option v-for="c in work.bundle?.chapters" :key="c.id" :value="c.id">第{{ c.idx }}章 {{ c.title }}</option>
      </select>
      <label v-if="!chosen">预计第 <input v-model.number="due" type="number" min="0" required /> 章</label>
      <select v-model="event" aria-label="关联证据事件">
        <option value="">仅关联章节</option>
        <option v-for="e in choices" :key="e.id" :value="e.id">{{ e.title }}</option>
      </select>
      <input v-model="note" placeholder="节点说明（可选）" />
      <button :disabled="busy">{{ chosen ? '记录提及' : '埋下伏笔' }}</button>
      <button v-if="chosen" type="button" :disabled="busy" @click="change('resolve', chosen)">在此回收</button>
    </form>
    <p v-if="error" role="alert">{{ error }} <button class="ghost" @click="emit('reload')">刷新</button></p>
    <p v-if="!list.length">暂无{{ archived ? '已回收' : '未收' }}伏笔。</p>
    <div
      v-else
      ref="board"
      class="board"
      :style="{ gridTemplateColumns: '164px repeat(' + Math.max(1, chapters.length) + ', 144px)' }"
    >
      <strong class="corner">伏笔 / 章序</strong>
      <strong v-for="c in chapters" :key="c.id" class="tick" :class="{ now: c.id === work.chapterId }"
        >第{{ c.idx }}章</strong
      >
      <div v-if="!chapters.length"><button @click="emit('reset')">恢复全部章节</button></div>
      <template v-for="{ t, pts, actual, outside, end } in tracks" :key="t.id">
        <div class="name" :class="{ chosen: target === t.id }">
          <strong>{{ t.title }}</strong>
          <small :class="{ warn: status(t) === '已逾期' }">{{ status(t) }}</small>
          <small v-if="archived">{{ actual?.n ? '第' + actual.n + '章回收' : '回收位置未知' }}</small>
          <small v-if="!archived && t.dueChapter > Number(work.bundle?.chapters.at(-1)?.idx || 0)"
            >→ 第{{ t.dueChapter }}章</small
          >
          <button v-if="outside.length" class="ghost" @click="emit('reset')">
            ↔ 恢复 {{ outside.length }} 个节点
          </button>
          <button v-if="!archived" class="ghost" @click="target = t.id">提及 / 回收</button>
          <button class="ghost" :disabled="busy" @click="change(archived ? 'reopen' : 'defer', t)">
            {{ archived ? '重开' : '延后一章' }}
          </button>
        </div>
        <div v-if="!chapters.length"></div>
        <div
          v-for="c in chapters"
          :key="c.id"
          class="cell"
          :class="{
            now: c.id === work.chapterId,
            left: c.idx > t.plantedChapter && c.idx <= end,
            right: c.idx >= t.plantedChapter && c.idx < end,
          }"
        >
          <template v-for="p in pts.filter((x) => x.n === c.idx)" :key="p.index">
            <button :class="{ ghost: p.kind === 'mention' }" @click="inspect(p)">
              {{ label(p) }} {{ p.note || events.find((e) => e.id === p.eventId)?.title }}
            </button>
            <button v-if="p.eventId" class="ghost detach" :disabled="busy" @click="detach(t, p)">解除关联</button>
          </template>
          <span v-if="t.dueChapter === c.idx" class="due">▽ 预计回收</span>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.panel {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  background: var(--paper);
}
.bar,
form {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
}
form {
  max-height: 32%;
  overflow: auto;
}
input,
select,
button {
  padding: 6px;
  max-width: 160px;
  font-size: 12px;
  overflow-wrap: anywhere;
}
input[type='number'] {
  width: 58px;
}
.board {
  display: grid;
  position: relative;
  overflow: auto;
  align-content: start;
  flex: 1;
}
.board > div,
.board > strong {
  padding: 10px;
  border-right: 1px solid var(--line);
  border-bottom: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.tick,
.corner,
.name {
  position: sticky;
  background: var(--panel);
  z-index: 2;
}
.tick,
.corner {
  top: 0;
  text-align: center;
}
.corner,
.name {
  left: 0;
}
.corner {
  z-index: 3;
}
.name small {
  display: block;
  margin: 4px 0;
}
.now,
.chosen {
  background: #f7e2d4;
}
.cell {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
}
.left::before,
.right::after {
  content: '';
  position: absolute;
  width: 51%;
  top: 50%;
  border-bottom: 2px dashed #b98974;
}
.left::before {
  left: 0;
}
.right::after {
  right: 0;
}
.cell > * {
  z-index: 1;
  max-width: 100%;
}
.cell .detach {
  font-size: 11px;
  padding: 2px 5px;
  color: var(--muted);
}
.cell .ghost,
.due {
  background: var(--panel);
}
.due {
  border: 1px dashed #ac7961;
  padding: 4px;
  border-radius: 4px;
  font-size: 12px;
}
small {
  color: var(--muted);
}
.warn,
p {
  color: var(--seal);
  margin: 10px;
}
</style>
