<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { api } from '../../api'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type Beat = { chapterId: string; idx: number; title: string; count: number; event: string; facts: string[] }
type Lane = { characterId: string; name: string; beats: Beat[] }
type Col = { id: string; idx: number; title: string; status: string; summary: string; place?: string }
type Place = { id: string; name: string; chapters: number[] }
type Thread = { id: string; title: string; plantedChapter: number; dueChapter: number; status: string }
type TimelineEvent = {
  id: string
  chapterId: string
  idx: number
  title: string
  summary: string
  source: string
  place: string
  label: string
}
type Proposal = { id: string; kind: string; status: string; text: string; chapter: number }

const work = useWorkStore()
const agent = useAgentStore()
const citations = useCitationStore()
const emit = defineEmits<{
  jump: [characterId: string, chapterId: string]
  openChapter: [chapterId: string]
}>()

const lanes = ref<Lane[]>([])
const cols = ref<Col[]>([])
const places = ref<Place[]>([])
const threads = ref<Thread[]>([])
const events = ref<TimelineEvent[]>([])
const proposals = ref<Proposal[]>([])
const proposalCount = ref(0)
const err = ref('')
const busy = ref('')
const threadTitle = ref('')
const threadDue = ref(0)

const hasDraftBody = computed(() => (work.bundle?.chapters || []).some((c) => c.status !== 'confirmed' && !!(c.body || '').trim()))
const hasConfirmed = computed(() => cols.value.some((c) => c.status === 'confirmed'))

function beatOf(lane: Lane, chapterId: string) {
  return lane.beats.find((b) => b.chapterId === chapterId)
}

function eventsInChapter(chapterId: string) {
  return events.value.filter((e) => e.chapterId === chapterId)
}

/** 事泳道：每个事件一行；同章多事件各自占行 */
const eventRows = computed(() => {
  const list = events.value.slice()
  list.sort((a, b) => a.idx - b.idx || a.title.localeCompare(b.title, 'zh'))
  return list
})

async function load() {
  if (!work.bundle) return
  err.value = ''
  try {
    const res = await api.get<{
      lanes: Lane[]
      chapters: Col[]
      events?: TimelineEvent[]
      proposalCount: number
      proposals?: Proposal[]
      places: Place[]
      threads: Thread[]
    }>(`/api/v1/works/${work.bundle.id}/timeline`)
    lanes.value = res.lanes || []
    cols.value = res.chapters || []
    places.value = res.places || []
    threads.value = res.threads || []
    events.value = res.events || []
    proposals.value = res.proposals || []
    proposalCount.value = res.proposalCount || 0
    if (!threadDue.value) threadDue.value = (work.chapter?.idx || 1) + 1
  } catch (e: any) {
    err.value = e.message || String(e)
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
    await api.post(`/api/v1/threads/${id}/resolve`)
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
    await load()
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

function threadTone(th: Thread) {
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
    label: ev.source === 'plan' ? `计划·${ev.title}` : `事件·${ev.title}`,
  })
}

function openEvent(ev: TimelineEvent) {
  citeEvent(ev)
  if (ev.chapterId) emit('openChapter', ev.chapterId)
}

function placeInChapter(place: Place, idx: number) {
  return (place.chapters || []).includes(idx)
}

function openChapter(c: Col) {
  emit('openChapter', c.id)
}

onMounted(load)
watch(() => work.bundle?.id, load)
watch(() => work.chapter?.status, load)
watch(() => work.bundle?.events?.length, load)
watch(() => work.midView, (v) => {
  if (v === 'timeline') void load()
})
watch(
  () => work.chapterId,
  () => {
    if (work.midView !== 'timeline') return
    void nextTick(() => {
      document.querySelector('.timeline-table thead th.current')?.scrollIntoView({ inline: 'center', block: 'nearest' })
    })
  },
)
</script>

<template>
  <div class="timeline">
    <p v-if="err" class="err">{{ err }}</p>
    <p class="hint timeline-legend">
      <span><strong>人</strong>格子 → 跳正文出场</span>
      <span><strong>地 / 事</strong>格子 → 进引用篮并打开该章</span>
      <span><strong>章头</strong>（下表第一行）→ 打开正文</span>
      <template v-if="proposalCount"> · 建议 {{ proposalCount }} 条见下方</template>
    </p>

    <div v-if="!cols.length" class="hint" style="padding: 12px">还没有章节。先写或导入一章。</div>
    <div v-else class="timeline-scroll">
      <table class="timeline-table">
        <thead>
          <tr>
            <th class="lane-name">泳道</th>
            <th v-for="c in cols" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                class="chapter-head"
                :class="{ current: c.id === work.chapterId }"
                type="button"
                :title="'查看本章；点「打开」进正文'"
                @click="work.chapterId = c.id"
              >
                <div class="chapter-head-main">第{{ c.idx }}章<template v-if="c.id === work.chapterId"> · 当前</template></div>
                <small>{{ c.status === 'confirmed' ? '确认' : '草稿' }} · {{ c.title || '未命名' }}</small>
              </button>
              <button class="ghost appear-chip" type="button" style="margin-top: 4px" @click="openChapter(c)">打开正文</button>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="cols.length + 1">人</th>
          </tr>
          <tr v-if="!lanes.length">
            <th class="lane-name">—</th>
            <td :colspan="cols.length" class="hint">
              <template v-if="hasDraftBody">有正文时会扫描出场；若仍为空，检查角色名是否写进正文。</template>
              <template v-else>写正文或导入后，出场会按章显示在这里。</template>
            </td>
          </tr>
          <tr v-for="lane in lanes" :key="lane.characterId">
            <th class="lane-name">{{ lane.name }}</th>
            <td v-for="c in cols" :key="c.id" :class="{ current: c.id === work.chapterId }">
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
            <th class="lane-name lane-head" :colspan="cols.length + 1">地</th>
          </tr>
          <tr v-if="!places.length">
            <th class="lane-name">—</th>
            <td :colspan="cols.length" class="hint">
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
            <td v-for="c in cols" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                v-if="placeInChapter(p, c.idx)"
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
            <th class="lane-name lane-head" :colspan="cols.length + 1">
              事
              <small v-if="eventRows.length" class="lane-count">{{ eventRows.length }}</small>
            </th>
          </tr>
          <tr v-if="!eventRows.length">
            <th class="lane-name">—</th>
            <td :colspan="cols.length" class="hint">
              章纲保存会产生「计划」事件；确认章后沉淀确认事件。灰底为计划，未写入正文事实。
            </td>
          </tr>
          <tr v-for="ev in eventRows" :key="ev.id" class="event-row">
            <th class="lane-name">
              <button
                class="ghost appear-chip event-name"
                :class="{ plan: ev.source === 'plan' }"
                type="button"
                :title="ev.summary || ev.title"
                @click="citeEvent(ev)"
              >
                {{ ev.source === 'plan' ? '计划·' : '' }}{{ ev.title || '事件' }}
              </button>
            </th>
            <td v-for="c in cols" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <button
                v-if="ev.chapterId === c.id"
                class="beat event-beat"
                :class="{ plan: ev.source === 'plan' }"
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
          <tr v-if="eventRows.length && cols.some((c) => c.place && !eventsInChapter(c.id).length)">
            <th class="lane-name"><span class="hint">章地点（无事件卡）</span></th>
            <td v-for="c in cols" :key="c.id" :class="{ current: c.id === work.chapterId }">
              <span v-if="c.place && !eventsInChapter(c.id).length" class="hint place-only" :title="c.place">
                {{ c.place }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="timeline-side">
      <div class="timeline-side-block">
        <div class="hint">线索</div>
        <div class="timeline-side-scroll">
          <div
            v-for="th in threads.filter((t) => t.status !== 'resolved')"
            :key="th.id"
            class="item"
            :class="{ overdue: threadTone(th) === 'overdue', due: threadTone(th) === 'due' }"
          >
            <span>
              {{ th.title }}
              （第{{ th.plantedChapter }}章种下
              <template v-if="th.dueChapter"> · 第{{ th.dueChapter }}章到期</template>
              <template v-if="threadTone(th) === 'overdue'"> · 已逾期</template>
              <template v-else-if="threadTone(th) === 'due'"> · 本章到期</template>
              ）
            </span>
            <button class="ghost appear-chip" type="button" :disabled="busy === th.id" @click="deferThread(th.id)">
              延后一章
            </button>
            <button class="ghost appear-chip" type="button" :disabled="busy === th.id" @click="resolveThread(th.id)">
              收回
            </button>
          </div>
        </div>
        <div class="form-row">
          <input v-model="threadTitle" placeholder="新线索，例如：文件袋里还有什么" />
          <input v-model.number="threadDue" type="number" min="1" style="width: 72px" title="到期章" />
          <button class="ghost" type="button" :disabled="busy === 'thread'" @click="addThread">记下</button>
        </div>
      </div>

      <div v-if="proposals.length" class="timeline-side-block">
        <div class="hint">待采用建议（{{ proposalCount }}）</div>
        <div class="timeline-side-scroll">
          <div v-for="p in proposals" :key="p.id" class="item proposal-item">
            <span>
              <template v-if="p.chapter">第{{ p.chapter }}章 · </template>{{ p.text }}
            </span>
            <button class="ghost appear-chip" type="button" :disabled="busy === p.id" @click="acceptProposal(p.id)">
              采用
            </button>
            <button class="ghost appear-chip" type="button" :disabled="busy === p.id" @click="rejectProposal(p.id)">
              忽略
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
