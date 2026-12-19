<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import { VueFlow, Handle, MarkerType, Position, useVueFlow } from '@vue-flow/core'
import { api } from '../../api'
import { describe, neighborhood, position, type Graph, type Chapter, type Edit, type Edge } from './relation'
import type { Entry, Projection } from './projection'
const props = defineProps<{
  browse: string
  chapters: Chapter[]
  data: Projection
  preferred: string[]
  saved: string
}>()
const emit = defineEmits<{
  scene: [id: string, ch: string]
  chapter: [id: string]
  event: [entry: Entry]
  edit: [edit: Edit]
  select: [person: string, id: string]
}>()
const pending = ref(false)
const graph = shallowRef<Graph>(),
  compare = ref(''),
  center = ref(''),
  selected = ref(''),
  changed = ref(false),
  expanded = ref(false),
  error = ref('')
const index = computed(() => props.chapters.findIndex((c) => c.id === props.browse))
const earlier = computed(() => props.chapters.slice(0, index.value))
const reference = computed(() => (earlier.value.some((c) => c.id === compare.value) ? compare.value : ''))
const root = computed(
  () =>
    [center.value, ...props.preferred].find((id) => graph.value?.tracks.some((t) => t.id === id)) ||
    graph.value?.edges[0]?.fromId ||
    '',
)
const names = computed(() => new Map(graph.value?.tracks.map((t) => [t.id, t.name])))
const name = (id: string) => names.value.get(id)
const local = computed(() => neighborhood(graph.value?.edges || [], root.value, expanded.value))
const lines = computed(() => local.value.filter((e) => !changed.value || e.change !== 'same'))
const edge = computed(
  () =>
    lines.value.find((e) => e.id === selected.value) ||
    lines.value.find((e) => e.change !== 'same') ||
    lines.value[0],
)
const last = computed(() =>
  edge.value?.stages.filter((s) => s.chapterId && s.chapterId !== props.browse).at(-1),
)
const reverse = computed(() =>
  local.value.filter((e) => e.fromId === edge.value?.toId && e.toId === edge.value?.fromId),
)
const slots = new Map<string, number>()
watch(root, () => slots.clear(), { flush: 'sync' })
const flow = useVueFlow('story-relations')
function focus(id: string) {
  if (id === root.value) return
  center.value = id
  selected.value = ''
  nextTick(() => flow.fitView())
}
watch([root, edge, pending], () =>
  emit('select', pending.value ? '' : root.value, pending.value ? '' : edge.value?.id || ''),
)
watch(
  () => props.saved,
  (id) => {
    selected.value = id
    changed.value = false
  },
)
watch(
  [() => props.data, () => props.browse, reference],
  async (_, __, cleanup) => {
    const controller = new AbortController()
    cleanup(() => controller.abort())
    pending.value = true
    error.value = ''
    try {
      const query = new URLSearchParams({ throughChapterId: props.browse, compareChapterId: reference.value })
      const g = await api.get<Graph>(
        '/api/v1/works/' + props.data.workId + '/story-canvas/relations?' + query,
        controller.signal,
      )
      if (!controller.signal.aborted) {
        graph.value = g
        if (!center.value && root.value) center.value = root.value
        if (props.saved && selected.value === props.saved && !local.value.some((e) => e.id === props.saved)) {
          const line = g.edges.find((e) => e.id === props.saved)
          if (line) center.value = line.fromId
        }
      }
    } catch (e: any) {
      if (!controller.signal.aborted) {
        error.value = e.message
        graph.value = undefined
      }
    } finally {
      if (!controller.signal.aborted) pending.value = false
    }
  },
  { immediate: true },
)
// Limit the diagram only. The full directional list remains keyboard accessible.
const pairs = computed(() => {
  const pairs = new Map<string, Edge[]>()
  for (const e of lines.value) {
    const key = JSON.stringify([e.fromId, e.toId].sort())
    if (!pairs.has(key)) pairs.set(key, [])
    pairs.get(key)!.push(e)
  }

  return [...pairs.values()]
})
const visiblePairs = computed(() => {
  const limit = 10
  const visible = pairs.value.slice(0, limit)
  if (edge.value && !visible.some((pair) => pair.includes(edge.value!))) {
    const chosen = pairs.value.find((pair) => pair.includes(edge.value!))
    if (chosen) visible[limit - 1] = chosen
  }
  return visible
})
const nodes = computed(() => {
  const ids = new Set(visiblePairs.value.flat().flatMap((e) => [e.fromId, e.toId]))
  return [...ids].map((id) => {
    const p = position(id, root.value, slots)
    return {
      id,
      type: 'person',
      data: { name: name(id) },
      position: p,
      style: {
        width: '104px',
        textAlign: 'center' as const,
        padding: '10px',
        border: '1px solid',
        borderRadius: '24px',
        fontSize: '14px',
        background: id === root.value ? 'var(--seal)' : 'var(--panel)',
        color: id === root.value ? 'white' : 'var(--ink)',
        borderColor: 'var(--seal)',
        cursor: 'pointer',
      },
    }
  })
})
const groups = computed(() => {
  const coords = new Map(nodes.value.map((n) => [n.id, n.position]))
  return visiblePairs.value.map((pair) => {
    const e = pair.find((v) => v.id === edge.value?.id) || pair.find((v) => v.change !== 'same') || pair[0]!
    const color = e.change === 'same' ? '#82776b' : e.change === 'new' ? '#277769' : '#ae452d'
    const label = describe(e)
    const a = coords.get(e.fromId)!,
      b = coords.get(e.toId)!
    const side = a.x === b.x ? (a.y < b.y ? 'bottom' : 'top') : a.x < b.x ? 'right' : 'left'
    const opposite = { left: 'right', right: 'left', top: 'bottom', bottom: 'top' }
    return {
      id: e.id,
      sourceHandle: 'out-' + side,
      targetHandle: 'in-' + opposite[side],
      source: e.fromId,
      target: e.toId,
      type: 'straight',
      label:
        (label.length > 13 ? label.slice(0, 12) + '…' : label) +
        (pair.length > 1 ? ' · ' + pair.length + '条' : ''),
      markerEnd: { type: MarkerType.ArrowClosed, color, width: 18, height: 18 },
      style: { stroke: color, strokeWidth: e.id === edge.value?.id ? 2.4 : 1.5 },
      labelShowBg: true,
      labelBgPadding: [5, 4] as [number, number],
      labelStyle: { fill: color, fontSize: '14px' },
      labelBgStyle: { fill: '#fffaf2' },
    }
  })
})
function pick(id: string) {
  const offscreen = !visiblePairs.value.some((pair) => pair.some((e) => e.id === id))
  selected.value = id
  if (offscreen) nextTick(() => flow.fitView())
}
</script>
<template>
  <section class="lens">
    <div class="bar">
      <button :disabled="index <= 0" @click="emit('chapter', chapters[index - 1]!.id)">上一章</button>
      <b>第 {{ chapters[index]?.idx }} 章末</b>
      <input
        aria-label="浏览章末"
        type="range"
        min="0"
        :max="chapters.length - 1"
        :value="index"
        @input="emit('chapter', chapters[Number(($event.target as HTMLInputElement).value)]!.id)"
      />
      <button :disabled="index >= chapters.length - 1" @click="emit('chapter', chapters[index + 1]!.id)">
        下一章
      </button>
      <select
        aria-label="对比章节"
        :value="reference"
        @change="compare = ($event.target as HTMLSelectElement).value"
      >
        <option value="">{{ index ? '对比上一章' : '对比初始设定' }}</option>
        <option v-for="c in earlier" :key="c.id" :value="c.id">对比第 {{ c.idx }} 章</option>
      </select>
      <label><input type="checkbox" v-model="changed" />仅看变化</label>
    </div>
    <p v-if="error">{{ error }}</p>
    <div class="body" v-else-if="graph" :style="{ visibility: pending ? 'hidden' : 'visible' }">
      <div class="left">
        <div class="bar">
          <select
            v-if="root"
            aria-label="焦点人物"
            :value="root"
            @change="focus(($event.target as HTMLSelectElement).value)"
          >
            <option v-for="p in graph.tracks" :key="p.id" :value="p.id">聚焦 · {{ p.name }}</option>
          </select>
          <button v-if="root" :aria-pressed="expanded" @click="expanded = !expanded">
            {{ expanded ? '收起第二层' : '展开更多' }}
          </button>
          <small class="fit" v-if="pairs.length > visiblePairs.length"
            >图中 {{ visiblePairs.length }} / {{ pairs.length }} 对 · 列表可切换</small
          >
          <button v-if="lines.length" class="fit" @click="flow.fitView()">适应画面</button>
          <button @click="emit('edit', { person: root })">＋ 新建关系线</button>
        </div>
        <div v-if="lines.length" class="plot">
          <VueFlow
            id="story-relations"
            :nodes="nodes"
            :edges="groups"
            :nodes-draggable="false"
            :nodes-connectable="false"
            :delete-key-code="null"
            :min-zoom="0.2"
            fit-view-on-init
            @node-click="focus($event.node.id)"
            @edge-click="pick($event.edge.id)"
          >
            <template #node-person="{ data }">
              <template
                v-for="side in [Position.Left, Position.Right, Position.Top, Position.Bottom]"
                :key="side"
              >
                <Handle :position="side" type="source" :id="'out-' + side" />
                <Handle :position="side" type="target" :id="'in-' + side" />
              </template>
              {{ data.name }}
            </template>
          </VueFlow>
        </div>
        <p v-else>
          {{
            changed
              ? '当前范围没有变化，取消「仅看变化」可查看已有关系。'
              : '截至本章尚无关系记录。可从剧情事件记录双方的关系变化。'
          }}
        </p>
        <div class="list">
          <button v-for="e in lines" :key="e.id" :aria-pressed="e.id === edge?.id" @click="pick(e.id)">
            <span>{{ name(e.fromId) }} → {{ name(e.toId) }}</span
            ><b :class="e.change">{{ describe(e) }}</b>
          </button>
        </div>
      </div>
      <aside v-if="edge">
        <small>章末关系 · {{ lines.length }} 条可见</small>
        <h3>{{ name(edge.fromId) }} → {{ name(edge.toId) }}</h3>
        <strong :class="edge.change">{{ describe(edge) }}</strong>
        <p>反向 · {{ reverse.map((e) => e.value).join('、') || '未知' }}</p>
        <button @click="emit('edit', { edge })">新增转折</button>
        <button v-if="last" @click="emit('chapter', last.chapterId)">上一次变化</button>
        <ol>
          <li v-for="s in edge.stages" :key="s.id">
            <button v-if="s.sceneId" @click="emit('scene', s.sceneId, s.chapterId)">
              第 {{ s.idx }} 章 · {{ s.sceneTitle }} 场末
            </button>
            <small v-else>{{ s.idx ? '第 ' + s.idx + ' 章末' : '初始设定' }}</small>
            <p class="changed" v-if="s.review">章末值和最后一次场末转折不同，请复核。</p>
            <b>{{ s.value }}</b>
            <p>{{ s.note || '缘由未记录' }}</p>
            <button
              v-if="s.evidence?.id"
              @click="emit('event', { chapterId: s.evidence.chapterId, eventId: s.evidence.id })"
            >
              第 {{ s.evidence.idx }} 章 · 回到{{ s.evidence.title }}
            </button>
            <small v-else>{{ s.evidence?.missing ? '事件已失效' : '独立记录' }}</small>
            <button v-if="s.id && !s.sceneId" @click="emit('edit', { edge, stage: s })">修正记录</button>
          </li>
        </ol>
      </aside>
    </div>
  </section>
</template>
<style scoped>
.lens,
.left {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  min-width: 0;
}
.body {
  display: flex;
  min-height: 0;
  flex: 1;
}
.bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  padding: 9px 12px;
  border-bottom: 1px solid var(--line);
}
input {
  accent-color: var(--seal);
  vertical-align: middle;
}
input[type='range'] {
  flex: 1;
  min-width: 70px;
}
button,
select {
  border: 1px solid var(--line);
  background: var(--panel);
  color: var(--ink);
  padding: 5px 8px;
  border-radius: 6px;
  cursor: pointer;
  font: inherit;
  max-width: 100%;
}
button:hover,
[aria-pressed='true'] {
  background: #f7eade;
  color: var(--seal);
}
button:disabled {
  opacity: 0.5;
}
.plot {
  flex: 1;
  min-height: 140px;
  background: radial-gradient(#ddd4c7 0.8px, transparent 0.9px) 0 0/18px 18px;
}
.plot :deep(.vue-flow__handle) {
  opacity: 0;
}
.plot :deep(.vue-flow__edge-text) {
  paint-order: stroke;
  stroke: #fffaf2;
  stroke-width: 4px;
}
.plot :deep(.vue-flow__edge) {
  cursor: pointer;
}
.list {
  overflow: auto;
  max-height: 34%;
}
.list button {
  display: flex;
  width: 100%;
  justify-content: space-between;
  border-radius: 0;
  border-width: 1px 0 0;
  padding: 10px 16px;
  gap: 12px;
  overflow-wrap: anywhere;
}
aside {
  width: clamp(218px, 29%, 330px);
  overflow: auto;
  border-left: 1px solid var(--line);
  padding: 16px;
  overflow-wrap: anywhere;
}
h3 {
  margin: 6px 0;
}
small,
.same {
  color: var(--muted);
}
.changed {
  color: var(--seal);
}
.new {
  color: #277769;
}
ol {
  padding-left: 14px;
  margin: 22px 0;
}
li {
  list-style: none;
  position: relative;
  border-left: 1px solid var(--line);
  padding: 0 0 22px 15px;
}
li:before {
  content: '';
  position: absolute;
  left: -5px;
  top: 6px;
  border-radius: 50%;
  width: 9px;
  height: 9px;
  background: var(--seal);
}
li b {
  display: block;
  margin-top: 4px;
}
li p {
  margin: 4px 0;
}
aside button {
  margin: 4px 4px 0 0;
}
.left > p {
  padding: 20px;
}
@container (max-width:650px) {
  .plot,
  .fit {
    display: none;
  }
  .body {
    display: block;
    overflow: auto;
  }
  .list {
    max-height: 200px;
  }
  aside {
    width: auto;
    border-top: 1px solid var(--line);
  }
}
</style>
