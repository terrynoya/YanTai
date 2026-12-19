<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { VueFlow, MarkerType, Position } from '@vue-flow/core'
import { api } from '../../api'
import type { Page, SceneEvent, Cause } from './scenes'
const props = defineProps<{
  page: Page
  base: string
  through: string
  chapter: string
  initial: string
  arrange: boolean
}>()
const emit = defineEmits<{ preview: [data: object]; read: [e: SceneEvent]; select: [id: string] }>()
const root = ref(
  props.page.events.find((e) => e.id === props.initial)?.id ||
    props.page.events.find((e) => e.chapterId === props.chapter)?.id ||
    props.page.events[0]?.id ||
    '',
)
const depth = ref(1),
  from = ref(root.value),
  to = ref(''),
  kind = ref('cause'),
  reason = ref(''),
  error = ref('')
const graph = ref<{ edges: Cause[]; events: SceneEvent[]; more: boolean }>()
const kinds: Record<string, string> = { cause: '导致', related: '相关', uncertain: '依据不足' }
const byId = computed(() => new Map(props.page.events.map((e) => [e.id, e])))
const title = (id: string) => byId.value.get(id)?.title || '未知'
watch(
  [root, depth, () => props.page],
  async (_, __, cleanup) => {
    const abort = new AbortController()
    cleanup(() => abort.abort())
    graph.value = undefined
    error.value = ''
    from.value = root.value
    to.value = ''
    reason.value = ''
    emit('select', root.value)
    if (!root.value) return
    try {
      const q = new URLSearchParams({
        eventId: root.value,
        depth: String(depth.value),
        throughChapterId: props.through,
      })
      graph.value = await api.get(props.base + '/causes?' + q, abort.signal)
    } catch (e: any) {
      if (!abort.signal.aborted) error.value = e.message
    }
  },
  { immediate: true },
)
const nodes = computed(() => {
  const pos = new Map([[root.value, 0]])
  for (let i = 0; i < depth.value; i++)
    for (const e of graph.value?.edges || []) {
      if (pos.has(e.fromId) && !pos.has(e.toId)) pos.set(e.toId, pos.get(e.fromId)! + 1)
      if (pos.has(e.toId) && !pos.has(e.fromId)) pos.set(e.fromId, pos.get(e.toId)! - 1)
    }
  for (const e of graph.value?.events || []) if (!pos.has(e.id)) pos.set(e.id, 0)
  const used = new Map<number, number>()
  return [...pos].map(([id, x]) => {
    const n = used.get(x) || 0
    used.set(x, n + 1)
    return {
      id,
      label: '第 ' + byId.value.get(id)?.idx + ' 章 · ' + title(id),
      position: { x: x * 270, y: n * 112 },
      sourcePosition: Position.Right,
      targetPosition: Position.Left,
      style: {
        cursor: 'pointer',
        borderColor: 'var(--seal)',
        background: id === root.value ? 'var(--seal)' : 'var(--panel)',
        color: id === root.value ? 'white' : 'var(--ink)',
        borderRadius: '10px',
      },
    }
  })
})
function wire(link: { source: string | null; target: string | null }) {
  if (!props.arrange || !link.source || !link.target || link.source === link.target) return
  from.value = link.source
  to.value = link.target
}
const edges = computed(
  () =>
    graph.value?.edges.map((e) => ({
      id: e.id,
      source: e.fromId,
      target: e.toId,
      label: kinds[e.kind],
      markerEnd: e.kind === 'cause' ? MarkerType.ArrowClosed : undefined,
      style: {
        stroke: e.kind === 'cause' ? '#a04530' : '#807566',
        strokeWidth: 2,
        strokeDasharray: e.kind === 'cause' ? '' : '5 4',
      },
    })) || [],
)
function connect() {
  emit('preview', {
    op: 'causes',
    edges: [{ fromId: from.value, toId: to.value, kind: kind.value, reason: reason.value }],
  })
}
</script>
<template>
  <div v-if="root" class="cause">
    <header>
      追踪事件
      <select v-model="root" aria-label="追踪事件">
        <option v-for="e in page.events" :value="e.id" :key="e.id">第 {{ e.idx }} 章 · {{ e.title }}</option>
      </select>
      <button v-if="byId.get(root)" @click="emit('read', byId.get(root)!)">回到事件</button>
      <button v-if="graph?.more && depth < 3" @click="depth++">展开一层</button>
      <button v-if="depth > 1" @click="depth = 1">返回一层</button>
    </header>
    <div v-if="arrange" class="edit">
      <select aria-label="起因" v-model="from">
        <option v-for="e in page.events" :value="e.id" :key="e.id">第 {{ e.idx }} 章 · {{ e.title }}</option>
      </select>
      <select aria-label="关联类型" v-model="kind">
        <option v-for="(name, k) in kinds" :key="k" :value="k">{{ name }}</option>
      </select>
      <select aria-label="结果" v-model="to">
        <option value="">选择结果</option>
        <option v-for="e in page.events" :value="e.id" :key="e.id" :disabled="e.id === from">
          第 {{ e.idx }} 章 · {{ e.title }}
        </option>
      </select>
      <input placeholder="为什么会产生这个结果？" v-model="reason" />
      <button :disabled="!to || from === to" @click="connect">预览连线</button>
    </div>
    <p v-if="error">{{ error }}</p>
    <template v-if="graph">
      <small
        >实线 → 已确认因果　虚线 · 相关或依据不足　点击节点切换中心{{
          arrange ? ' · 拖线选择起因和结果' : ''
        }}</small
      >
      <div class="diagram" v-if="edges.length">
        <VueFlow
          id="canvas-cause"
          :key="root + depth"
          :nodes="nodes"
          :edges="edges"
          :nodes-draggable="false"
          :nodes-connectable="arrange"
          @connect="wire"
          :delete-key-code="null"
          fit-view-on-init
          @node-click="root = $event.node.id"
        />
      </div>
      <p v-else>尚无关联。进入「编排」后，选择原因和结果建立第一条连线。</p>
      <div class="rows">
        <article v-for="e in graph.edges" :key="e.id">
          <button @click="root = e.fromId">{{ title(e.fromId) }}</button> {{ kinds[e.kind] }}
          {{ e.kind === 'cause' ? '→' : '···' }} <button @click="root = e.toId">{{ title(e.toId) }}</button>
          <button v-if="arrange" @click="emit('preview', { op: 'causes', remove: [e.id] })">解除</button>
          <p>{{ e.reason || '未记录说明' }}</p>
        </article>
      </div>
    </template>
  </div>
  <p v-else>当前范围还没有可以追踪的剧情事件或独立计划。</p>
</template>
<style scoped>
.cause {
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  overflow: auto;
}
.diagram {
  flex: 1;
  min-height: 210px;
  background: radial-gradient(#ddd4c7 1px, transparent 1px) 0 0/18px 18px;
}
.rows {
  max-height: 36%;
  overflow: auto;
  flex-shrink: 0;
}
button,
select,
input {
  padding: 7px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--panel);
  color: var(--ink);
  max-width: 100%;
  font: inherit;
}
header,
.edit {
  display: flex;
  gap: 7px;
  align-items: center;
  flex-wrap: wrap;
}
select,
input {
  min-width: 90px;
  flex: 1;
}
article {
  border-top: 1px solid var(--line);
  padding: 8px;
}
p,
small {
  color: var(--muted);
}
@container (max-width:580px) {
  .diagram {
    display: none;
  }
  .rows {
    max-height: none;
  }
}
</style>
