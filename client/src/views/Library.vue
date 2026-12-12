<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, type Work } from '../api'
import { lastWorkId } from '../lastWork'

const router = useRouter()
const items = ref<Work[]>([])
const title = ref('开发作品')
const genre = ref('测试')
const err = ref('')
const savedId = ref(lastWorkId())

const last = computed(() => items.value.find((w) => w.id === savedId.value) || items.value[0] || null)

async function load() {
  const res = await api.get<{ items: Work[] }>('/api/v1/works')
  items.value = res.items || []
}

async function create() {
  err.value = ''
  try {
    const w = await api.post<Work>('/api/v1/works', { title: title.value, genre: genre.value })
    await router.push(`/w/${w.id}`)
  } catch (e: any) {
    err.value = e.message || String(e)
  }
}

function openLast() {
  if (last.value) void router.push(`/w/${last.value.id}`)
}

onMounted(load)
</script>

<template>
  <div class="library">
    <h1>NOVELEDITOR</h1>
    <p class="hint">导入、校对、生成、确认都在同一部作品里完成。日常测试打开下面这一部即可，不必每次新建。</p>
    <div v-if="last" class="library-head">
      <button type="button" @click="openLast">继续《{{ last.title }}》</button>
    </div>
    <div class="library-head">
      <input v-model="title" placeholder="作品标题" @keydown.enter="create" />
      <input v-model="genre" placeholder="类型" style="max-width: 140px" />
      <button class="ghost" type="button" @click="create">另建一部</button>
    </div>
    <p v-if="err" class="err">{{ err }}</p>
    <div class="work-list">
      <RouterLink v-for="w in items" :key="w.id" class="work-card" :to="`/w/${w.id}`">
        <div>{{ w.title }}</div>
        <small>{{ w.genre || '未分类' }}{{ w.id === last?.id ? ' · 最近' : '' }}</small>
      </RouterLink>
      <p v-if="!items.length" class="hint">还没有作品，可点「另建一部」。空库启动后端时会自动建「开发作品」。</p>
    </div>
  </div>
</template>
