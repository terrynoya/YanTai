<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'
import { emptyTime, tickLabel, timeLabel, type TimelineEvent, type StoryTime } from './story'

const props = defineProps<{
  event: TimelineEvent
  revision: string
  storyAxis: boolean
  chapterId?: string
  ord?: number
  target?: TimelineEvent
}>()
const emit = defineEmits<{ close: []; saved: [id: string]; refresh: [] }>()
const work = useWorkStore()
const original = props.event
const baseRevision = props.revision
const endpoint = '/api/v1/works/' + work.bundle!.id + '/timeline/changes'
const chapter = ref(props.chapterId || original.chapterId)
const ord = ref(props.ord ?? original.ord)
const dest = computed(() => work.bundle?.chapters.find((c) => c.id === chapter.value))
const dialog = ref<HTMLDialogElement>()
const busy = ref(false)
const error = ref('')
const conflict = ref(false)
const target = props.target?.timing
const old = original.timing
const start = ref<number | null>(target?.start ?? null)
const clock = ref(target?.clock || old.clock || 'day')
const day = ref(start.value == null ? null : Math.floor(start.value / 1440) + 1)
const date = ref(
  clock.value === 'date' && start.value != null ? new Date(start.value * 60000).toISOString().slice(0, 10) : '',
)
const at = ref(
  start.value == null || target?.end !== start.value + 1
    ? ''
    : new Date(start.value * 60000).toISOString().slice(11, 16),
)
const duration = old.start == null ? 1 : old.end! - old.start
const preview = ref<{ previewHash: string; affected: string[]; impact: string[]; json: string; label: string }>()
const changed = computed(() => baseRevision !== props.revision)
function time(): StoryTime {
  let tick = start.value
  if (clock.value === 'day' || clock.value === 'date') {
    if (!at.value || (clock.value === 'day' ? !Number.isInteger(day.value) : !date.value))
      throw Error('请补全目标日期和时刻')
    const [h, m] = at.value.split(':').map(Number)
    tick =
      (clock.value === 'day' ? (day.value! - 1) * 1440 : Date.parse(date.value + 'T00:00:00Z') / 60000) +
      (h || 0) * 60 +
      (m || 0)
  }
  if (!Number.isSafeInteger(tick)) throw Error('请填写目标刻度')
  const mode = clock.value === 'date' ? 'date' : clock.value === 'day' ? 'day' : 'custom'
  return {
    ...emptyTime(),
    mode,
    clock: clock.value,
    start: tick,
    end: tick! + duration,
    raw: tickLabel(clock.value, tick!),
  }
}
async function check() {
  busy.value = true
  error.value = ''
  try {
    const t = props.storyAxis ? time() : null
    const move = t
      ? { op: 'move_story_time', story: { time: t } }
      : { op: 'move_chapter', chapterId: chapter.value, ord: ord.value }
    const data = {
      ...move,
      eventId: original.id,
      baseRevision,
      requestId: Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-'),
    }
    const json = JSON.stringify(data)
    const result = await api.post<{ previewHash: string; affected: string[]; impact: string[] }>(
      endpoint + '/preview',
      data,
    )
    preview.value = { ...result, json, label: t ? t.raw : '第' + dest.value?.idx + '章 · 序号 ' + ord.value }
  } catch (e: any) {
    error.value = e.message
    conflict.value = e.code === 'TIMELINE_CONFLICT'
  } finally {
    busy.value = false
  }
}
function refreshAfterConflict() {
  emit('close')
  emit('refresh')
}
async function commit() {
  if (!preview.value || busy.value || changed.value) return
  busy.value = true
  try {
    await api.post(endpoint, { ...JSON.parse(preview.value.json), previewHash: preview.value.previewHash })
    emit('saved', original.id)
  } catch (e: any) {
    error.value = e.message
    conflict.value = e.code === 'TIMELINE_CONFLICT'
  } finally {
    busy.value = false
  }
}
watch([chapter, ord, day, date, at, clock, start], () => {
  preview.value = undefined
  error.value = ''
})
onMounted(() => {
  dialog.value?.showModal()
  if (props.chapterId || (target?.start != null && target.end === target.start + 1)) void check()
})
</script>
<template>
  <dialog ref="dialog" @cancel.prevent="!busy && emit('close')">
    <form @submit.prevent="check">
      <h3>移动计划 · {{ original.title }}</h3>
      <fieldset :disabled="busy">
        <template v-if="storyAxis">
          <p>仅调整故事时间，保留原章与时长。相对时间会转为固定时间。</p>
          <select aria-label="目标时钟" v-model="clock">
            <option value="day">相对日</option>
            <option value="date">日期</option>
            <option v-if="!['day', 'date'].includes(clock)" :value="clock">{{ clock }}</option>
          </select>
          <label v-if="clock === 'day'">第 <input v-model.number="day" type="number" required /> 天</label>
          <input v-else-if="clock === 'date'" v-model="date" aria-label="日期" type="date" required />
          <label v-else>目标刻度 <input v-model.number="start" type="number" required /></label>
          <input v-if="['day', 'date'].includes(clock)" v-model="at" type="time" aria-label="目标时刻" required />
        </template>
        <template v-else>
          <p>仅调整章序，保留故事时间。</p>
          <select v-model="chapter" aria-label="目标章">
            <option v-for="c in work.bundle?.chapters" :key="c.id" :value="c.id">
              第{{ c.idx }}章 {{ c.title }}
            </option>
          </select>
          <label>章内序号 <input type="number" v-model.number="ord" min="0" required /></label>
        </template>
      </fieldset>
      <div v-if="preview" class="impact">
        <strong
          >{{ storyAxis ? timeLabel(original) : '第' + original.idx + '章 · 序号 ' + original.ord }} →
          {{ preview.label }}</strong
        >
        <p v-for="name in preview.affected" :key="name">关联时间变化 · {{ name }}</p>
        <p v-for="(text, i) in preview.impact" :key="i">{{ text }}</p>
        <p>不会改动正文或场景顺序。</p>
      </div>
      <p v-if="error || changed" role="alert">{{ error || '时间线已更新，请重新选择计划' }}</p>
      <footer>
        <button type="button" class="ghost" :disabled="busy" @click="emit('close')">取消</button>
        <button
          v-if="conflict || changed"
          type="button"
          @click="refreshAfterConflict"
        >
          刷新
        </button>
        <button v-else-if="preview" type="button" :disabled="busy" @click="commit">确认移动</button>
        <button v-else :disabled="busy">预览影响</button>
      </footer>
    </form>
  </dialog>
</template>
<style scoped>
dialog {
  width: min(500px, 92vw);
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--panel);
  color: var(--ink);
  overflow-wrap: anywhere;
}
dialog::backdrop {
  background: #20160966;
}
fieldset {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 0;
  border: 0;
}
input,
select {
  padding: 7px;
  max-width: 210px;
}
input[type='number'] {
  width: 100px;
}
p {
  margin: 5px 0 10px;
  width: 100%;
}
.impact {
  background: var(--paper);
  padding: 12px;
  margin-top: 16px;
  border-left: 3px solid var(--seal);
}
footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 14px;
}
</style>
