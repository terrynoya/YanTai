<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'

export type RailNode = {
  id: string
  kind: string
  title: string
  summary?: string
  offset: number
  ratio: number
  actors?: string[]
  place?: string
  source?: string
  offsetQuality?: string
}

const props = defineProps<{
  nodes: RailNode[]
  activeId: string
  collapsed?: boolean
}>()

const emit = defineEmits<{
  jump: [node: RailNode]
  timeline: []
  'update:collapsed': [boolean]
}>()

const listEl = ref<HTMLElement | null>(null)

const activeIndex = computed(() => props.nodes.findIndex((n) => n.id === props.activeId))

watch(
  () => props.activeId,
  async () => {
    await nextTick()
    const row = listEl.value?.querySelector('.rail-row.active') as HTMLElement | null
    row?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  },
)

function kindLabel(kind: string) {
  switch (kind) {
    case 'event':
      return '事'
    case 'outline':
      return '纲'
    case 'appearance':
      return '人'
    case 'thread':
      return '线'
    case 'section':
      return '节'
    default:
      return '·'
  }
}

function subline(n: RailNode) {
  const bits = [...(n.actors || [])]
  if (n.place) bits.push(n.place)
  if (n.summary && n.summary !== n.title) bits.push(n.summary)
  return bits.join(' · ')
}
</script>

<template>
  <aside class="body-rail" :class="{ collapsed }">
    <div class="rail-head">
      <span class="hint">{{ collapsed ? '轨' : '章节进度' }}</span>
      <button class="ghost appear-chip" type="button" @click="emit('update:collapsed', !collapsed)">
        {{ collapsed ? '展开' : '收起' }}
      </button>
    </div>
    <button v-if="!collapsed" class="ghost appear-chip" style="margin: 6px" @click="emit('timeline')">展开本章时间线</button>
    <div v-if="!nodes.length" class="hint" style="padding: 8px 10px">
      {{ collapsed ? '' : '确认或起草后生成进度节点' }}
    </div>
    <div v-else ref="listEl" class="rail-list">
      <button
        v-for="(n, i) in nodes"
        :key="n.id"
        type="button"
        class="rail-row"
        :class="{
          active: n.id === activeId,
          approx: n.offsetQuality === 'approx',
          plan: n.source === 'plan' || n.source === 'planned' || n.kind === 'outline',
        }"
        :title="subline(n) || n.title"
        @click="emit('jump', n)"
      >
        <span class="rail-track">
          <span class="rail-line" :class="{ first: i === 0, last: i === nodes.length - 1 }" />
          <span class="rail-dot" />
        </span>
        <span v-if="!collapsed" class="rail-text">
          <strong>
            <em class="rail-kind">{{ kindLabel(n.kind) }}</em>
            {{ n.title }}
          </strong>
          <small v-if="subline(n)">{{ subline(n) }}</small>
        </span>
      </button>
    </div>
    <p v-if="!collapsed && activeIndex >= 0" class="hint rail-foot">
      {{ activeIndex + 1 }} / {{ nodes.length }}
    </p>
  </aside>
</template>
