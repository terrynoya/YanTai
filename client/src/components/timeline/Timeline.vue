<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { api } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type Beat = { chapterId: string; idx: number; title: string; count: number; event: string; facts: string[] }
type Lane = { characterId: string; name: string; beats: Beat[] }
type Col = { id: string; idx: number; title: string; status: string; summary: string; place?: string }
type Place = { id: string; name: string; chapters: number[] }
type Thread = { id: string; title: string; plantedChapter: number; dueChapter: number; status: string }

const work = useWorkStore()
const citations = useCitationStore()
const emit = defineEmits<{ jump: [characterId: string, chapterId: string] }>()
const lanes = ref<Lane[]>([])
const cols = ref<Col[]>([])
const places = ref<Place[]>([])
const threads = ref<Thread[]>([])
const proposalCount = ref(0)
const err = ref('')
const threadTitle = ref('')
const threadDue = ref(0)

async function load() {
  if (!work.bundle) return
  err.value = ''
  try {
    const res = await api.get<{
      lanes: Lane[]
      chapters: Col[]
      proposalCount: number
      places: Place[]
      threads: Thread[]
    }>(`/api/v1/works/${work.bundle.id}/timeline`)
    lanes.value = res.lanes || []
    cols.value = res.chapters || []
    places.value = res.places || []
    threads.value = res.threads || []
    proposalCount.value = res.proposalCount || 0
    if (!threadDue.value) threadDue.value = (work.chapter?.idx || 1) + 1
  } catch (e: any) {
    err.value = e.message || String(e)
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

function threadTone(th: Thread) {
  const idx = work.chapter?.idx || 0
  if (th.dueChapter > 0 && th.dueChapter < idx) return 'overdue'
  if (th.dueChapter > 0 && th.dueChapter === idx) return 'due'
  return ''
}

function citePlace(p: Place) {
  citations.upsert({ id: `loc:${p.id}`, kind: 'location', label: `地点·${p.name}` })
}

function eventsOf(chapterId: string) {
  return (work.bundle?.events || []).filter((e) => e.chapterId === chapterId)
}

function eventLabel(c: Col) {
  const evs = eventsOf(c.id)
  const plan = evs.find((e) => e.source === 'plan')
  if (plan?.summary) return '计划·' + plan.summary.slice(0, 8)
  if (c.place) return c.place
  if (evs[0]) return evs[0].title.slice(0, 8)
  return '事件'
}

function eventTitle(c: Col) {
  return eventsOf(c.id)
    .map((e) => e.summary || e.title)
    .filter(Boolean)
    .join(' / ') || c.summary
}

function citeChapterEvent(c: Col) {
  const ev = eventsOf(c.id).find((e) => e.source !== 'plan') || eventsOf(c.id)[0]
  if (!ev) return
  citations.upsert({ id: `event:${ev.id}`, kind: 'event', label: `事件·${ev.title}` })
}

function placeInChapter(place: Place, idx: number) {
  return (place.chapters || []).includes(idx)
}

onMounted(load)
watch(() => work.bundle?.id, load)
watch(() => work.chapter?.status, load)
watch(() => work.bundle?.events?.length, load)
</script>

<template>
  <div class="timeline">
    <p v-if="err" class="err">{{ err }}</p>
    <p class="hint" style="padding: 8px 12px">
      人 / 地 / 事三泳道。点人格跳正文；点地点或事件可进引用篮。
      <template v-if="proposalCount">待采用建议 {{ proposalCount }} 条。</template>
    </p>
    <div class="side-section" style="display: flex; flex-wrap: wrap; gap: 12px">
      <div>
        <div class="hint">线索</div>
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
          <button class="ghost appear-chip" type="button" @click="deferThread(th.id)">延后一章</button>
          <button class="ghost appear-chip" type="button" @click="resolveThread(th.id)">收回</button>
        </div>
        <div class="form-row">
          <input v-model="threadTitle" placeholder="新线索，例如：文件袋里还有什么" />
          <input v-model.number="threadDue" type="number" min="1" style="width: 72px" title="到期章" />
          <button class="ghost" type="button" @click="addThread">记下</button>
        </div>
      </div>
    </div>

    <div v-if="!cols.length" class="hint" style="padding: 12px">还没有章节。先写或导入一章。</div>
    <div v-else class="timeline-scroll">
      <table class="timeline-table">
        <thead>
          <tr>
            <th class="lane-name">泳道</th>
            <th v-for="c in cols" :key="c.id">
              <div>第{{ c.idx }}章</div>
              <small>{{ c.status === 'confirmed' ? '确认' : '草稿' }}</small>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="cols.length + 1">人</th>
          </tr>
          <tr v-if="!lanes.length">
            <th class="lane-name">—</th>
            <td :colspan="cols.length" class="hint">确认一章后才有角色出场刻度</td>
          </tr>
          <tr v-for="lane in lanes" :key="lane.characterId">
            <th class="lane-name">{{ lane.name }}</th>
            <td v-for="c in cols" :key="c.id">
              <button
                v-if="lane.beats.find((b) => b.chapterId === c.id)"
                class="beat"
                type="button"
                @click="emit('jump', lane.characterId, c.id)"
              >
                ×{{ lane.beats.find((b) => b.chapterId === c.id)?.count }}
              </button>
            </td>
          </tr>

          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="cols.length + 1">地</th>
          </tr>
          <tr v-if="!places.length">
            <th class="lane-name">—</th>
            <td :colspan="cols.length" class="hint">确认章后会抽出地点</td>
          </tr>
          <tr v-for="p in places" :key="p.id">
            <th class="lane-name">
              <button class="ghost appear-chip" type="button" @click="citePlace(p)">{{ p.name }}</button>
            </th>
            <td v-for="c in cols" :key="c.id">
              <button
                v-if="placeInChapter(p, c.idx)"
                class="beat place-beat"
                type="button"
                @click="citePlace(p)"
              >
                ●
              </button>
            </td>
          </tr>

          <tr class="lane-group">
            <th class="lane-name lane-head" :colspan="cols.length + 1">事</th>
          </tr>
          <tr>
            <th class="lane-name">本章事件</th>
            <td v-for="c in cols" :key="c.id">
              <button
                v-if="c.place || work.bundle?.events?.some((e) => e.chapterId === c.id)"
                class="beat event-beat"
                type="button"
                :title="eventTitle(c)"
                @click="citeChapterEvent(c)"
              >
                {{ eventLabel(c) }}
              </button>
              <span v-else class="hint">—</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
