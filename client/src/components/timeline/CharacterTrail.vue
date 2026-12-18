<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'
import { derived, fields, plan, storyColumns, timeLabel, type Fact, type TimelineEvent } from './story'

type State = Fact & { eventId: string; conflict: boolean; chapter: number }
const props = defineProps<{
  events: TimelineEvent[]
  all: TimelineEvent[]
  storyAxis: boolean
  revision: string
  initial: string
  selected: string
}>()
const emit = defineEmits<{ edit: [e: TimelineEvent]; focus: [id: string] }>()
const work = useWorkStore()
const actor = ref(props.initial || work.characters.find((p) => p.status !== 'ignored')?.id || '')
const at = ref(props.selected)
const audit = ref(false)
const state = ref<State[]>([])
const error = ref('')
const loading = ref(false)
const available = computed(() =>
  props.storyAxis ? storyColumns(props.events).flatMap((c) => c.events) : props.events,
)
const target = computed(() => available.value.find((e) => e.id === at.value))
const participates = (e: TimelineEvent) => e.actorIds?.includes(actor.value)
const involved = (e: TimelineEvent) => participates(e) || e.story.mentions?.includes(actor.value)
const rows = computed(() => {
  const cut = target.value
  return available.value.filter((e) => {
    if (!involved(e)) return false
    if (audit.value || !cut || e.id === cut.id) return true
    if (e.idx > cut.idx) return false
    if (e.idx === cut.idx) {
      const ev = e.story.evidence,
        end = cut.story.evidence
      if (
        !ev ||
        !end ||
        e.evidenceState !== 'bound' ||
        cut.evidenceState !== 'bound' ||
        ev.start + Array.from(ev.quote).length > end.start
      )
        return false
    }
    return (
      e.timing.clock === cut.timing.clock &&
      e.timing.end != null &&
      cut.timing.start != null &&
      e.timing.end <= cut.timing.start
    )
  })
})
const color = (e: TimelineEvent) => {
  if (plan(e)) return '计划'
  if (derived(e)) return '本章出场'
  if (!participates(e)) return '仅提及'
  if (
    e.evidenceState !== 'bound' ||
    work.bundle?.chapters.find((ch) => ch.id === e.chapterId)?.status !== 'confirmed'
  )
    return '待核实'
  return '已确认'
}
function prior(e: TimelineEvent, f: Fact) {
  const values = new Set<string>()
  let latest = -Infinity
  const start = e.timing.start
  if (start == null) return '未知'
  const list = props.all.filter(
    (x) =>
      color(x) === '已确认' &&
      (audit.value || x.idx < e.idx) &&
      x.timing.clock === e.timing.clock &&
      x.timing.end != null &&
      x.timing.end <= start &&
      x.story.facts?.some((v) => v.characterId === actor.value && v.field === f.field && v.subject === f.subject),
  )
  for (const x of list) latest = Math.max(latest, x.timing.start!)
  for (const x of list)
    if (x.timing.end! > latest)
      for (const v of x.story.facts || [])
        if (v.characterId === actor.value && v.field === f.field && v.subject === f.subject) values.add(v.value)
  return values.size > 1 ? '待判' : [...values][0] || '未知'
}
function focusCurrent() {
  at.value =
    available.value.find((e) => e.chapterId === work.chapter?.id && involved(e) && e.timing.start != null)?.id ||
    available.value.find((e) => e.chapterId === work.chapter?.id && involved(e))?.id ||
    available.value.find((e) => e.chapterId === work.chapter?.id)?.id ||
    available.value[0]?.id ||
    ''
}
defineExpose({ focusCurrent })
watch(
  available,
  () => {
    if (!target.value) focusCurrent()
  },
  { immediate: true },
)
watch(
  () => props.initial,
  (id) => {
    if (id) actor.value = id
  },
)
let seq = 0
watch(
  [at, actor, audit, () => props.revision],
  async () => {
    const n = ++seq
    state.value = []
    loading.value = false
    error.value = ''
    if (!at.value || !actor.value || !work.bundle) return
    emit('focus', at.value)
    loading.value = true
    const q = new URLSearchParams({
      characterId: actor.value,
      eventId: at.value,
      purpose: audit.value ? 'audit' : 'write',
    })
    try {
      const data = await api.get<{ items: State[] }>('/api/v1/works/' + work.bundle.id + '/timeline/state?' + q)
      if (n === seq) state.value = data.items
    } catch (e: any) {
      if (n === seq) error.value = e.message
    } finally {
      if (n === seq) loading.value = false
    }
  },
  { immediate: true },
)
</script>

<template>
  <div class="trail">
    <div class="bar">
      <select v-model="actor" aria-label="轨迹人物" @change="focusCurrent">
        <option v-for="c in work.characters.filter((c) => c.status !== 'ignored')" :key="c.id" :value="c.id">
          {{ c.name }}
        </option>
      </select>
      <label
        >查询时点
        <select v-model="at" aria-label="查询时点">
          <option v-for="e in available" :key="e.id" :value="e.id">
            第{{ e.idx }}章 · {{ e.title }} · {{ timeLabel(e) }}
          </option>
        </select>
      </label>
      <label><input v-model="audit" type="checkbox" /> 全书审稿</label>
    </div>
    <p v-if="!actor">请先添加人物。</p>
    <p v-else-if="!target">请先创建事件或调整筛选。</p>
    <template v-else>
      <p>
        {{ audit ? '审稿可见后文及同时段的记录。' : '续写只计入叙述位置与故事时间都在此之前的有效证据。' }}
        {{ target.timing.start == null ? '当前事件待定位，状态暂为未知。' : '' }}
      </p>
      <p v-if="error">{{ error }}</p>
      <div v-else class="values">
        <div v-for="field in fields" :key="field">
          <small>{{ field }}</small>
          <span v-if="!state.some((s) => s.field === field)">{{ loading ? '…' : '未知' }}</span>
          <button
            v-for="(v, i) in state.filter((s) => s.field === field)"
            :key="i"
            class="ghost"
            :class="{ warn: v.conflict }"
            @click="emit('edit', all.find((e) => e.id === v.eventId)!)"
          >
            {{ v.conflict ? '待判 · ' : '' }}{{ v.subject }} {{ v.value }} · 第{{ v.chapter }}章
          </button>
        </div>
      </div>
      <p v-if="!rows.length">在当前范围内未找到人物事件。可切换全书审稿或在事件中添加参与人。</p>
      <section v-for="e in rows" :key="e.id" :class="{ selected: at === e.id, mention: !participates(e) }">
        <small>第{{ e.idx }}章 · {{ timeLabel(e) }} · {{ color(e) }}</small>
        <div>
          <button class="ghost" @click="emit('edit', e)">{{ e.title }} ↗</button>
          <button v-if="at !== e.id" class="ghost" @click="at = e.id">查此时</button>
        </div>
        <div v-for="(f, i) in e.story.facts?.filter((x) => x.characterId === actor)" :key="i">
          {{ f.field }} {{ f.subject }}　{{ prior(e, f) }} → {{ f.value }}
        </div>
        <small v-if="e.story.evidence"
          >{{ e.evidenceState === 'stale' ? '待重绑 · ' : '' }}「{{ e.story.evidence.quote.slice(0, 90) }}」</small
        >
      </section>
    </template>
  </div>
</template>

<style scoped>
.trail {
  overflow: auto;
  flex: 1;
  padding: 0 16px 24px;
  background: var(--paper);
}
.bar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  position: sticky;
  top: 0;
  background: var(--panel);
  padding: 10px;
  z-index: 1;
}
select {
  max-width: 250px;
  padding: 6px;
}
.values {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(135px, 1fr));
  gap: 6px;
  margin-bottom: 14px;
}
.values > div {
  background: var(--panel);
  padding: 10px;
  border-radius: 6px;
}
small {
  display: block;
  color: var(--muted);
}
button {
  font-size: 13px;
  padding: 5px 8px;
  margin: 4px 6px 4px 0;
}
section {
  position: relative;
  padding: 10px 18px;
  border-left: 1px solid var(--seal);
  margin-left: 8px;
  overflow-wrap: anywhere;
}
section::before {
  content: '';
  position: absolute;
  top: 15px;
  left: -5px;
  width: 8px;
  height: 8px;
  border-radius: 100%;
  border: 1px solid var(--seal);
  background: var(--seal);
}
.mention::before {
  background: var(--panel);
}
.selected {
  background: #f6e3d3;
}
button.warn {
  color: var(--seal);
}
</style>
