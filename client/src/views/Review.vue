<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, type Character } from '../api'
import { rememberWork } from '../lastWork'
import { acquireLease, startLeaseHeartbeat, stopLeaseHeartbeat } from '../session'

type App = { chapterId: string; idx: number; title: string; count: number; snippet: string }
type Item = { character: Character; appearances: App[]; total: number }
type Pair = { leftId: string; rightId: string; left: string; right: string; reason: string; score: number }
type Prop = { id: string; kind: string; text: string; chapter: number }

const route = useRoute()
const router = useRouter()
const workId = computed(() => String(route.params.workId))
const pending = ref<Item[]>([])
const pairs = ref<Pair[]>([])
const none = ref<Item[]>([])
const pinned = ref(0)
const ignored = ref(0)
const targets = ref<{ id: string; name: string; status: string }[]>([])
const selectedId = ref('')
const err = ref('')
const intoId = ref('')
const splitName = ref('')
const proposals = ref<Prop[]>([])

const selected = computed(() => pending.value.find((x) => x.character.id === selectedId.value) || pending.value[0])

async function load() {
  err.value = ''
  const res = await api.get<{
    pending: Item[]
    mergePairs: Pair[]
    noAppearance: Item[]
    pinned: number
    ignored: number
    targets: { id: string; name: string; status: string }[]
  }>(`/api/v1/works/${workId.value}/review`)
  pending.value = res.pending || []
  pairs.value = res.mergePairs || []
  none.value = res.noAppearance || []
  pinned.value = res.pinned
  ignored.value = res.ignored
  targets.value = res.targets || []
  if (!pending.value.some((x) => x.character.id === selectedId.value)) {
    selectedId.value = pending.value[0]?.character.id || ''
  }
  const pr = await api.get<{ items: Prop[] }>(`/api/v1/works/${workId.value}/proposals`)
  proposals.value = pr.items || []
}

onMounted(async () => {
  rememberWork(workId.value)
  await acquireLease(workId.value, true)
  startLeaseHeartbeat(workId.value)
  await load()
})
onUnmounted(stopLeaseHeartbeat)

async function pin() {
  if (!selected.value) return
  await api.post(`/api/v1/characters/${selected.value.character.id}/pin`)
  await load()
}

async function ignore() {
  if (!selected.value) return
  await api.post(`/api/v1/characters/${selected.value.character.id}/ignore`)
  await load()
}

async function merge() {
  if (!selected.value || !intoId.value) return
  await api.post(`/api/v1/characters/${selected.value.character.id}/merge`, { intoId: intoId.value })
  intoId.value = ''
  await load()
}

async function split() {
  if (!selected.value || !splitName.value.trim()) return
  await api.post(`/api/v1/characters/${selected.value.character.id}/split`, { name: splitName.value.trim() })
  splitName.value = ''
  await load()
}

function goChapter(id: string) {
  const name = selected.value?.character.name || ''
  router.push(`/w/${workId.value}?chapter=${id}&name=${encodeURIComponent(name)}`)
}

async function acceptProp(id: string) {
  await api.post(`/api/v1/proposals/${id}/accept`)
  await load()
}

async function rejectProp(id: string) {
  await api.post(`/api/v1/proposals/${id}/reject`)
  await load()
}

function applyPair(p: Pair) {
  selectedId.value = p.leftId
  intoId.value = p.rightId
}

const others = computed(() =>
  targets.value.filter((x) => x.id !== selected.value?.character.id),
)
const aliases = computed(() => {
  try {
    return JSON.parse(selected.value?.character.aliasesJson || '[]') as string[]
  } catch {
    return []
  }
})
</script>

<template>
  <div class="review">
    <aside class="pane">
      <div class="pane-h">校对台</div>
      <div class="side-section">
        <RouterLink :to="`/w/${workId}`">← 工作台</RouterLink>
        <p class="hint" style="margin-top: 8px">待校对 {{ pending.length }} · 已钉死 {{ pinned }} · 已忽略 {{ ignored }}</p>
      </div>
      <div class="pane-h">待处理</div>
      <div class="side-section">
        <div
          v-for="it in pending"
          :key="it.character.id"
          class="item"
          :class="{ active: it.character.id === selected?.character.id }"
          @click="selectedId = it.character.id"
        >
          <span>{{ it.character.name }}</span>
          <small>{{ it.total }} 次</small>
        </div>
        <p v-if="!pending.length" class="hint">没有待校对角色。导入结果已可当作者事实使用。</p>
      </div>
    </aside>
    <main class="review-mid">
      <p v-if="err" class="err">{{ err }}</p>
      <template v-if="selected">
        <h2>{{ selected.character.name }}</h2>
        <p class="hint">{{ selected.character.bio }}</p>
        <p v-if="aliases.length" class="hint">别名：{{ aliases.join('、') }}</p>
        <h3 class="pane-h" style="padding-left: 0">出场证据</h3>
        <div v-for="ap in selected.appearances" :key="ap.chapterId" class="evidence" @click="goChapter(ap.chapterId)">
          <strong>第 {{ ap.idx }} 章 · {{ ap.title }}</strong>
          <small> ×{{ ap.count }}</small>
          <p>{{ ap.snippet || '（本章有名字但未截到上下文）' }}</p>
        </div>
        <p v-if="!selected.appearances.length" class="hint">无出场记录，更可能是噪声名，建议忽略。</p>
      </template>
      <p v-else class="hint">从左侧选一个待校对角色。</p>
    </main>
    <aside class="pane">
      <div class="pane-h">操作</div>
      <div class="side-section" v-if="selected">
        <button type="button" @click="pin">钉为作者事实</button>
        <button class="ghost" type="button" style="margin-top: 8px" @click="ignore">忽略（不当角色）</button>
        <p class="hint" style="margin-top: 14px">合并进另一角色（当前名会变成别名）</p>
        <select v-model="intoId">
          <option value="">选择目标</option>
          <option v-for="it in others" :key="it.id" :value="it.id">{{ it.name }}（{{ it.status === 'pinned' ? '已钉' : '待校' }}）</option>
        </select>
        <button class="ghost" type="button" style="margin-top: 8px" :disabled="!intoId" @click="merge">合并</button>
        <p class="hint" style="margin-top: 14px">从别名拆出新角色</p>
        <div class="form-row">
          <input v-model="splitName" placeholder="别名" />
        </div>
        <button class="ghost" type="button" style="margin-top: 8px" :disabled="!splitName.trim()" @click="split">拆分</button>
      </div>
      <div class="pane-h">账本建议</div>
      <div class="side-section">
        <div v-for="p in proposals" :key="p.id" class="item" style="flex-wrap: wrap">
          <span>{{ p.text }} · 第{{ p.chapter }}章</span>
          <small>
            <button class="ghost appear-chip" type="button" @click="acceptProp(p.id)">采用</button>
            <button class="ghost appear-chip" type="button" @click="rejectProp(p.id)">忽略</button>
          </small>
        </div>
        <p v-if="!proposals.length" class="hint">没有待采用的共同出场。</p>
      </div>
      <div class="pane-h">疑似同一人</div>
      <div class="side-section">
        <div v-for="p in pairs" :key="p.leftId + p.rightId" class="item" @click="applyPair(p)">
          <span>{{ p.left }} · {{ p.right }}</span>
          <small>{{ p.reason }}</small>
        </div>
        <p v-if="!pairs.length" class="hint">没有明显的合并建议。</p>
        <p v-if="none.length" class="hint" style="margin-top: 12px">无出场：{{ none.map((x) => x.character.name).join('、') }}</p>
      </div>
    </aside>
  </div>
</template>
