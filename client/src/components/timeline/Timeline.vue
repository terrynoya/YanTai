<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'

type Beat = { chapterId: string; idx: number; title: string; count: number; event: string; facts: string[] }
type Lane = { characterId: string; name: string; beats: Beat[] }
type Col = { id: string; idx: number; title: string; status: string; summary: string; place?: string }
type Place = { id: string; name: string; chapters: number[] }
type Thread = { id: string; title: string; plantedChapter: number; dueChapter: number; status: string }

const work = useWorkStore()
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

onMounted(load)
watch(() => work.bundle?.id, load)
watch(() => work.chapter?.status, load)
</script>

<template>
  <div class="timeline">
    <p v-if="err" class="err">{{ err }}</p>
    <p class="hint" style="padding: 8px 12px">
      按章排列出场。点格子跳到正文。确认章会写入账本；共同出场与线索在校对台采用后才入账。
      <template v-if="proposalCount">待采用建议 {{ proposalCount }} 条。</template>
    </p>
    <div class="side-section" style="display: flex; flex-wrap: wrap; gap: 12px">
      <div v-if="places.length">
        <div class="hint">地点</div>
        <span v-for="p in places" :key="p.id" class="chip">{{ p.name }} · 第{{ (p.chapters || []).join('/') }}章</span>
      </div>
      <div>
        <div class="hint">线索</div>
        <div v-for="th in threads.filter((t) => t.status !== 'resolved')" :key="th.id" class="item">
          <span>{{ th.title }}（第{{ th.plantedChapter }}章种下<template v-if="th.dueChapter"> · 第{{ th.dueChapter }}章到期</template>）</span>
          <button class="ghost appear-chip" type="button" @click="resolveThread(th.id)">收回</button>
        </div>
        <div class="form-row">
          <input v-model="threadTitle" placeholder="新线索，例如：文件袋里还有什么" />
          <input v-model.number="threadDue" type="number" min="1" style="width: 72px" title="到期章" />
          <button class="ghost" type="button" @click="addThread">记下</button>
        </div>
      </div>
    </div>
    <div v-if="!lanes.length" class="hint" style="padding: 12px">还没有确认稿出场。先确认一章，时间线才会有刻度。</div>
    <div v-else class="timeline-scroll">
      <table class="timeline-table">
        <thead>
          <tr>
            <th class="lane-name">角色</th>
            <th v-for="c in cols" :key="c.id">
              <div>第{{ c.idx }}章</div>
              <small>{{ c.status === 'confirmed' ? '确认' : '草稿' }}{{ c.place ? ' · ' + c.place : '' }}</small>
            </th>
          </tr>
        </thead>
        <tbody>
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
        </tbody>
      </table>
    </div>
  </div>
</template>
