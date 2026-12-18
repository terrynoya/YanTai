<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'
import { fields, derived, emptyTime, plan, type TimelineEvent, type Evidence, type Story } from './story'

const props = defineProps<{
  dirty: (id: string) => boolean
  event?: TimelineEvent
  chapterId: string
  evidence?: Evidence
  revision: string
  events: TimelineEvent[]
  lines: string[]
  places: string[]
}>()
const emit = defineEmits<{
  close: []
  saved: [id: string]
  jump: [id: string, evidence?: Evidence]
  refresh: []
}>()
const work = useWorkStore()
const original = props.event
const originalRevision = ref(props.revision)
const overview = !!original && derived(original)
const dialog = ref<HTMLDialogElement>()
const busy = ref(false)
const error = ref('')
const stale = ref(false)
const workId = work.bundle!.id
const base = '/api/v1/works/' + workId + '/timeline/changes'
const draft = reactive({
  eventId: original?.id || '',
  chapterId: original?.chapterId || props.chapterId,
  title:
    original?.title ||
    Array.from(props.evidence?.quote || '')
      .slice(0, 20)
      .join(''),
  summary: original?.summary || '',
  ord: original?.ord || 0,
  planned: original ? plan(original) : !props.evidence,
  actorIds: [...(original?.actorIds || [])],
})
const story = reactive<Story>(
  original
    ? JSON.parse(JSON.stringify(original.story))
    : {
        line: '主线',
        place: '',
        time: emptyTime(),
        cause: '',
        result: '',
        evidence: props.evidence,
      },
)
story.line ||= '主线'
story.time.mode ||= 'unknown'
story.cross ||= []
story.matches ||= []
story.mentions ||= []
story.facts ||= []
story.matchState ||= '已对应'
const chapter = computed(() => work.bundle?.chapters.find((c) => c.id === draft.chapterId))
const candidates = computed(() => props.events.filter((e) => e.id !== draft.eventId))
const quote = ref(story.evidence?.quote || '')
const day = ref(Math.floor((story.time.start ?? 0) / 1440) + 1)
const minute = (story.time.start ?? 0) - (day.value - 1) * 1440
const at = ref(
  story.time.end != null && story.time.end - (story.time.start ?? 0) === 1
    ? String(Math.floor(minute / 60)).padStart(2, '0') + ':' + String(minute % 60).padStart(2, '0')
    : '',
)
const date = ref(story.time.mode === 'date' ? new Date(story.time.start! * 60000).toISOString().slice(0, 10) : '')
const delta = ref(story.time.delta / 1440)
const preview = ref<{
  impact: string[]
  hash: string
  json: string
  affected: string[]
  op: string
  time: string
}>()
const linkTitle = (e: TimelineEvent) => '第' + e.idx + '章 · ' + e.title
const linked = computed(() =>
  candidates.value.filter(
    (e) => e.story.time.anchor === original?.id || (original && e.story.matches?.includes(original.id)),
  ),
)
const evidenceValid = computed(() => {
  const ev = story.evidence
  return (
    ev && !props.dirty(draft.chapterId) &&
    !(original?.evidenceState === 'stale' && ev.hash) &&
    Array.from(chapter.value?.body || '')
      .slice(ev.start, ev.start + Array.from(ev.quote).length)
      .join('') === ev.quote
  )
})
onMounted(() => dialog.value?.showModal())
watch(
  [draft, story, day, at, date, delta, quote],
  () => {
    preview.value = undefined
    error.value = ''
  },
  { deep: true },
)
watch(
  () => draft.planned,
  (value) => {
    if (value) story.matches = []
  },
)
watch(
  () => story.line,
  (value) => {
    story.cross = story.cross.filter((l) => l !== value)
  },
)

const occurrence = ref<number>()
watch([quote, () => chapter.value?.body, () => draft.chapterId], () => { occurrence.value = undefined })
watch(occurrence, () => { preview.value = undefined })
const occurrences = computed(() => {
  const body = chapter.value?.body || ''
  const q = quote.value
  const items: { index: number; context: string }[] = []
  if (!q.trim() || (evidenceValid.value && story.evidence?.quote === q)) return items
  for (let i = body.indexOf(q); i >= 0 && items.length < 51; i = body.indexOf(q, i + 1))
    items.push({ index:i, context: body.slice(Math.max(0, i - 16), i + q.length + 16) })
  return items
})
function bindQuote() {
  const body = chapter.value?.body || ''
  if (props.dirty(draft.chapterId)) throw Error('请保存正文后再绑定原文')
  const i = occurrence.value ?? body.indexOf(quote.value)
  if (i < 0 || !quote.value.trim()) throw Error('未找到这段原文，请核对章节和文字')
  if (occurrences.value.length > 1 && occurrence.value == null) throw Error('原文重复，请选择具体位置')
  return { start: Array.from(body.slice(0, i)).length, quote: quote.value, hash: '' }
}

function normalizedTime() {
  const t = { ...emptyTime(), mode: story.time.mode }
  switch (t.mode) {
    case 'day':
    case 'date': {
      if (t.mode === 'date' && !date.value) throw Error('请填写日期')
      if (t.mode === 'day' && !Number.isInteger(day.value)) throw Error('请输入天数')
      const base = t.mode === 'date' ? Date.parse(date.value + 'T00:00:00Z') / 60000 : (day.value - 1) * 1440
      const [h, m] = (at.value || '00:00').split(':').map(Number)
      t.start = base + (h || 0) * 60 + (m || 0)
      t.end = t.start + (at.value ? 1 : 1440)
      t.clock = t.mode
      t.raw = (t.mode === 'date' ? date.value : '第' + day.value + '天') + (at.value ? ' ' + at.value : '')
      break
    }
    case 'custom':
    case 'range':
      Object.assign(t, story.time, { anchor: '', delta: 0 })
      if (t.mode === 'custom' && ['day', 'date'].includes(t.clock)) throw Error('自定义时钟请使用独立名称')
      if (t.mode === 'range') t.clock = 'day'
      if (!t.clock.trim() || !Number.isInteger(t.start) || !Number.isInteger(t.end) || t.end! <= t.start!)
        throw Error('请填写时钟和有效起止刻度')
      if (!t.raw.trim()) t.raw = t.clock + ' ' + t.start + ' – ' + t.end
      break
    case 'relative':
    case 'same':
    case 'before':
    case 'after': {
      const anchor = candidates.value.find((e) => e.id === story.time.anchor)
      if (!anchor) throw Error('请指定基准事件')
      t.anchor = anchor.id
      t.delta = t.mode === 'relative' ? Math.round(delta.value * 1440) : 0
      t.raw =
        '「' +
        anchor.title +
        '」' +
        (t.mode === 'same'
          ? '同时'
          : t.mode === 'before'
            ? '之前'
            : t.mode === 'after'
              ? '之后'
              : (delta.value < 0 ? '前' : '后') + Math.abs(delta.value) + ' 天')
      break
    }
    case 'fuzzy':
      t.raw = story.time.raw
      break
  }
  return t
}

async function prepare(op: string) {
  if (busy.value) return
  if (originalRevision.value !== props.revision) {
    error.value = '数据已刷新，请核对草稿再预览'
    originalRevision.value = props.revision
    return
  }
  error.value = ''
  busy.value = true
  try {
    const evidence =
      op === 'archive' || overview || draft.planned || !quote.value.trim()
        ? undefined
        : evidenceValid.value && quote.value === story.evidence?.quote
          ? story.evidence
          : bindQuote()
    const payload = {
      ...draft,
      op,
      baseRevision: props.revision,
      requestId: Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-'),
      story: op === 'archive' ? story : { ...story, evidence, time: normalizedTime() },
    }
    const json = JSON.stringify(payload)
    const res = await api.post<{ previewHash: string; impact: string[]; affected: string[] }>(
      base + '/preview',
      payload,
    )
    preview.value = {
      impact: res.impact || [],
      hash: res.previewHash,
      json,
      affected: res.affected || [],
      op,
      time: payload.story.time.raw,
    }
  } catch (e: any) {
    error.value = e.message
    stale.value = e.code === 'TIMELINE_CONFLICT'
  } finally {
    busy.value = false
  }
}

async function commit() {
  if (!preview.value || busy.value) return
  busy.value = true
  try {
    const res = await api.post<{ id: string }>(base, {
      ...JSON.parse(preview.value.json),
      previewHash: preview.value.hash,
    })
    emit('saved', preview.value.op === 'archive' ? '' : res.id)
  } catch (e: any) {
    error.value = e.message
    stale.value = e.code === 'TIMELINE_CONFLICT'
  } finally {
    busy.value = false
  }
}
function refreshDraft() {
  emit('refresh')
  preview.value = undefined
  stale.value = false
}
function close() {
  if (!busy.value) emit('close')
}
</script>

<template>
  <dialog ref="dialog" aria-label="事件详情" @cancel.prevent="close">
    <form @submit.prevent="prepare(original ? 'edit' : 'create')">
      <header>
        <strong>{{ original ? '事件详情' : '新建事件' }}</strong>
        <button
          class="ghost"
          type="button"
          @click="emit('jump', draft.chapterId, evidenceValid ? story.evidence : undefined)"
        >
          {{ evidenceValid ? '查看原文' : '打开章节' }}
        </button>
        <button class="ghost" type="button" @click="close">关闭</button>
      </header>
      <main>
        <p v-if="overview" class="note">
          整章概述的标题、人物和摘要由{{ draft.planned ? '章纲' : '确认稿' }}维护。可在此标注时间和剧情线。
        </p>
        <fieldset :disabled="busy || overview">
          <div class="row">
            <select v-model="draft.chapterId" aria-label="所属章" :disabled="!!original && !plan(original)">
              <option v-for="c in work.bundle?.chapters" :key="c.id" :value="c.id">
                第{{ c.idx }}章 {{ c.title }}
              </option>
            </select>
            <label>章内序号 <input v-model.number="draft.ord" type="number" min="0" /></label>
            <label
              ><input
                v-model="draft.planned"
                type="checkbox"
                :disabled="!!quote.trim()"
                title="请先解除原文关联再改为计划"
              />
              计划</label
            >
          </div>
          <input
            v-model="draft.title"
            aria-label="事件名称"
            required
            maxlength="200"
            placeholder="事件名称（必填）"
          />
          <textarea v-model="draft.summary" aria-label="事件摘要" rows="2" placeholder="事件摘要"></textarea>
        </fieldset>
        <fieldset :disabled="busy">
          <legend>故事时间</legend>
          <div class="row">
            <select v-model="story.time.mode" aria-label="时间类型">
              <option
                v-for="(name, key) in {
                  unknown: '待定位',
                  day: '相对日',
                  date: '日期',
                  relative: '相对事件',
                  same: '同时',
                  before: '之前',
                  after: '之后',
                  range: '时间区间',
                  custom: '自定义纪年',
                  fuzzy: '模糊时间',
                }"
                :key="key"
                :value="key"
              >
                {{ name }}
              </option>
            </select>
            <template v-if="['day', 'date'].includes(story.time.mode)">
              <label v-if="story.time.mode === 'day'"
                >第 <input v-model.number="day" type="number" required /> 天</label
              >
              <input v-else v-model="date" type="date" required aria-label="日期" />
              <input v-model="at" type="time" aria-label="时刻" title="不填表示全天" />
            </template>
            <template v-if="['relative', 'before', 'after', 'same'].includes(story.time.mode)">
              <select v-model="story.time.anchor" required aria-label="基准事件">
                <option value="">选择基准事件</option>
                <option v-for="e in candidates" :key="e.id" :value="e.id">{{ linkTitle(e) }}</option>
              </select>
              <label v-if="story.time.mode === 'relative'"
                >偏移 <input v-model.number="delta" type="number" step="any" required /> 天（负数为提前）</label
              >
            </template>
          </div>
          <template v-if="['range', 'custom'].includes(story.time.mode)">
            <input
              v-if="story.time.mode === 'custom'"
              v-model="story.time.clock"
              placeholder="纪年名称，如苍澜历"
              required
            />
            <small>从第 1 天零时起，以分钟为刻度，结束值不含在内。</small>
            <div class="row">
              <label>开始 <input v-model.number="story.time.start" type="number" required /></label>
              <label>结束 <input v-model.number="story.time.end" type="number" required /></label>
            </div>
          </template>
          <input
            v-if="['range', 'custom', 'fuzzy'].includes(story.time.mode)"
            v-model="story.time.raw"
            placeholder="原文时间，如天启三年冬"
          />
          <small>主归属线可直接输入新名称。交汇事件在多条线上共享同一条记录。</small>
          <label>主归属线 <input v-model="story.line" list="plotlines" placeholder="输入名称创建支线" /></label>
          <datalist id="plotlines">
            <option v-for="line in lines" :key="line">{{ line }}</option>
          </datalist>
          <div v-if="lines.some((l) => l !== story.line)" class="row">
            交汇
            <label v-for="l in lines.filter((l) => l !== story.line)" :key="l"
              ><input v-model="story.cross" type="checkbox" :value="l" /> {{ l }}</label
            >
          </div>
        </fieldset>
        <fieldset v-if="!overview" :disabled="busy">
          <legend>参与人与地点</legend>
          <div class="row cast">
            <label v-for="p in work.characters.filter((c) => c.status !== 'ignored')" :key="p.id"
              ><input
                v-model="draft.actorIds"
                type="checkbox"
                :disabled="story.mentions?.includes(p.id)"
                :value="p.id"
              />
              {{ p.name }}</label
            >
          </div>
          <details :open="!!story.mentions?.length">
            <summary>仅提及 · {{ story.mentions?.length }} 人</summary>
            <div class="row cast">
              <label
                v-for="p in work.characters.filter(
                  (c) => c.status !== 'ignored' && !draft.actorIds.includes(c.id),
                )"
                :key="p.id"
              >
                <input v-model="story.mentions" type="checkbox" :value="p.id" /> {{ p.name }}
              </label>
            </div>
          </details>
          <div class="row">
            <strong>人物变化</strong>
            <button
              type="button"
              class="ghost"
              :disabled="!draft.actorIds.length"
              @click="
                story.facts!.push({ characterId: draft.actorIds[0]!, field: '位置', subject: '', value: '' })
              "
            >
              ＋ 状态
            </button>
          </div>
          <small>选择参与人后记录变化。知情事项须明确填写，只有带有效原文的确认稿可用于续写。</small>
          <div v-for="(fact, i) in story.facts" :key="i" class="row fact">
            <select v-model="fact.characterId" aria-label="状态人物" required>
              <option v-for="id in draft.actorIds" :key="id" :value="id">
                {{ work.characters.find((p) => p.id === id)?.name }}
              </option>
            </select>
            <select v-model="fact.field" aria-label="状态类别" @change="fact.subject = ''">
              <option v-for="field in fields" :key="field">{{ field }}</option>
            </select>
            <button type="button" class="ghost" @click="story.facts!.splice(i, 1)">删除</button>
            <input
              v-if="['知情', '持有物', '关系'].includes(fact.field)"
              v-model.trim="fact.subject"
              required
              placeholder="事项、物品或关系对象"
            />
            <input v-model.trim="fact.value" required placeholder="变化后的状态" />
          </div>
          <input v-model="story.place" list="event-places" placeholder="地点" />
          <datalist id="event-places">
            <option v-for="p in places" :key="p">{{ p }}</option>
          </datalist>
          <input v-model="story.cause" placeholder="起因" /><input v-model="story.result" placeholder="结果" />
          <template v-if="!draft.planned">
            <label
              >原文证据
              <textarea v-model="quote" rows="3" placeholder="粘贴本章原文，唯一匹配后绑定"></textarea>
            </label>
            <div v-if="occurrences.length && !dirty(draft.chapterId)">
              <small>{{ occurrences.length > 50 ? '匹配过多，请补充上下文' : '请核对原文位置，预览并确认后绑定' }}</small>
              <template v-if="occurrences.length <= 50">
                <label v-for="(item,i) in occurrences" :key="item.index">
                  <input v-if="occurrences.length > 1" v-model="occurrence" type="radio" :value="item.index">
                  第 {{ i+1 }} 处 · {{ item.context }}
                </label>
              </template>
            </div>
            <p v-if="story.evidence && !evidenceValid" class="warn">
              原文已变化，请核对后重新绑定。清空可解除关联。
            </p>
            <details v-if="candidates.some(plan)" :open="story.matches.length > 0">
              <summary>对应计划 · {{ story.matches.length }}</summary>
              <div v-for="p in candidates.filter(plan)" :key="p.id">
                <label><input v-model="story.matches" type="checkbox" :value="p.id" /> {{ linkTitle(p) }}</label>
              </div>
              <select v-model="story.matchState" aria-label="实现程度">
                <option>已对应</option>
                <option>部分实现</option>
                <option>未实现</option>
              </select>
            </details>
          </template>
        </fieldset>
        <div v-if="linked.length">关联事件：{{ linked.map(linkTitle).join('、') }}</div>
      </main>
      <footer>
        <p v-if="error" role="alert" class="warn">
          {{ error }}
          <button
            v-if="stale"
            type="button"
            @click="refreshDraft"
          >
            刷新并保留草稿
          </button>
        </p>
        <template v-if="preview">
          <p>
            {{
              preview.op === 'archive' ? '移除此事件' : '保存事件「' + draft.title + '」'
            }}，正文和场景顺序保持不变。{{
              preview.affected.length ? '关联时间将变化：' + preview.affected.join('、') : ''
            }}
          </p>
          <small v-for="item in preview.impact" :key="item">{{ item }}</small>
          <small v-if="original && preview.op === 'edit'">
            第{{ original.idx }}章 → 第{{ chapter?.idx }}章 · {{ original.story.line || '主线' }} →
            {{ story.line || '主线' }} · {{ original.story.time.raw || '待定位' }} → {{ preview.time || '待定位' }}
          </small>
          <button type="button" class="ghost" @click="preview = undefined">返回修改</button>
          <button type="button" :disabled="busy" @click="commit">
            确认{{ preview.op === 'archive' ? '移除' : '保存' }}
          </button>
        </template>
        <template v-else>
          <button
            v-if="original && !overview"
            type="button"
            class="ghost"
            :disabled="busy"
            @click="prepare('archive')"
          >
            移除事件
          </button>
          <button :disabled="busy || stale">预览变更</button>
        </template>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
dialog {
  padding: 0;
  width: min(560px, 94vw);
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--panel);
  color: var(--ink);
  box-shadow: var(--shadow);
}
dialog::backdrop {
  background: #20160966;
}
form {
  display: flex;
  flex-direction: column;
  max-height: 87vh;
  font:
    14px/1.6 system-ui,
    sans-serif;
}
header,
footer,
.row,
label {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
header,
footer {
  padding: 12px 18px;
  border-bottom: 1px solid var(--line);
}
header strong {
  margin-right: auto;
  font-size: 16px;
}
main {
  overflow: auto;
  padding: 12px 18px;
}
footer {
  justify-content: flex-end;
  border-top: 1px solid var(--line);
}
fieldset {
  display: grid;
  gap: 10px;
  border: 0;
  padding: 8px 0 14px;
  min-width: 0;
}
legend {
  color: var(--seal);
  font-weight: bold;
}
select,
input,
textarea {
  padding: 7px;
  max-width: 100%;
  min-width: 0;
}
input[type='number'] {
  width: 84px;
}
input:not([type]),
textarea {
  flex: 1 1 70%;
  width: 100%;
}
p {
  margin: 0;
  width: 100%;
}
.fact {
  padding: 8px;
  background: var(--paper);
  border-radius: 6px;
}
.cast {
  max-height: 108px;
  overflow: auto;
}
.warn {
  color: var(--seal);
}
.note,
small {
  color: var(--muted);
}
</style>
