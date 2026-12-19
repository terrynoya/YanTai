<script setup lang="ts">
import { ref, onMounted, computed } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'
import PlanMove from '../timeline/PlanMove.vue'
import type { TimelineEvent } from '../timeline/story'
const props = defineProps<{ chapter: string; enabled: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const work = useWorkStore(),
  base = '/api/v1/works/' + work.bundle!.id + '/timeline'
type Timeline = {
  revision: string
  undo?: { id: string; label: string }
  chapters: { id: string; idx: number; events: TimelineEvent[] | null }[]
}
const data = ref<Timeline>(),
  moving = ref<{ event: TimelineEvent; axis: boolean; dest?: string }>(),
  err = ref(''),
  drag = ref<TimelineEvent>()
const plans = computed(
  () =>
    data.value?.chapters.find((c) => c.id === props.chapter)?.events?.filter((e) => e.source === 'planned') ||
    [],
)
async function load() {
  try {
    data.value = await api.get<Timeline>(base)
  } catch (e: any) {
    err.value = e.message
  }
}
async function saved() {
  moving.value = undefined
  await load()
  emit('saved')
}
async function undo() {
  const d = data.value
  if (!d?.undo) return
  try {
    await api.post(base + '/changes/' + d.undo.id + '/undo', {
      requestId: crypto.randomUUID(),
      baseRevision: d.revision,
    })
    await saved()
  } catch (e: any) {
    err.value = e.message
  }
}
function drop(id: string) {
  if (drag.value && props.enabled) moving.value = { event: drag.value, axis: false, dest: id }
  drag.value = undefined
}
onMounted(load)
</script>
<template>
  <section v-if="enabled">
    <strong>独立计划 · 章序与故事时间分别调整</strong>
    <p v-if="!plans.length">本章没有可移动的独立计划。</p>
    <div v-for="p in plans" :key="p.id" draggable="true" @dragstart="drag = p" @dragend="drag = undefined">
      ⠿ {{ p.title }}
      <button @click="moving = { event: p, axis: false }">移动章序</button>
      <button @click="moving = { event: p, axis: true }">调整故事时间</button>
    </div>
    <div v-if="drag" class="targets">
      <button v-for="c in data?.chapters" :key="c.id" @dragover.prevent @drop.prevent="drop(c.id)">
        第 {{ c.idx }} 章
      </button>
    </div>
    <button v-if="data?.undo" @click="undo">撤销时间线最近操作 · {{ data.undo.label }}</button>
    <p v-if="err">{{ err }}</p>
    <PlanMove
      v-if="moving && data"
      :event="moving.event"
      :revision="data.revision"
      :story-axis="moving.axis"
      :chapter-id="moving.dest"
      @close="moving = undefined"
      @refresh="load"
      @saved="saved"
    />
  </section>
</template>
<style scoped>
section {
  border-top: 1px solid var(--line);
  padding: 14px 2px;
  margin-top: 14px;
}
button {
  padding: 6px;
  border: 1px solid var(--line);
  color: var(--ink);
  background: var(--panel);
  margin: 5px 2px;
  border-radius: 6px;
  cursor: pointer;
}
.targets {
  max-height: 150px;
  overflow: auto;
}
</style>
