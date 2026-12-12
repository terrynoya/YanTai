<script setup lang="ts">
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import { VueFlow } from '@vue-flow/core'

type FlowNode = {
  id: string
  type?: string
  position: { x: number; y: number }
  data: { entityId: string; name: string; role: string; hint?: string }
}
type FlowEdge = {
  id: string
  source: string
  target: string
  label?: string
  data?: { relationId: string }
}
import { nextTick, onMounted, ref, watch } from 'vue'
import { api, type CanvasDoc, type Character } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'
import CharacterNode from './CharacterNode.vue'

const emit = defineEmits<{ jump: [characterId: string] }>()
const work = useWorkStore()
const citations = useCitationStore()

const nodes = ref<FlowNode[]>([])
const edges = ref<FlowEdge[]>([])
// Vue Flow 自定义节点类型与组件签名不完全对齐
const nodeTypes = { character: CharacterNode } as any
const saveTimer = ref<number | null>(null)
const ready = ref(false)
const hydrating = ref(false)

function charOf(id: string): Character | undefined {
  return work.characters.find((c) => c.id === id)
}

function parseCanvas(raw: string): CanvasDoc {
  try {
    return JSON.parse(raw || '{"nodes":[],"edges":[]}')
  } catch {
    return { nodes: [], edges: [] }
  }
}

function hydrate() {
  hydrating.value = true
  const page = work.page
  if (!page) {
    nodes.value = []
    edges.value = []
    void nextTick(() => {
      hydrating.value = false
    })
    return
  }
  const doc = parseCanvas(page.canvasJson)
  const nextNodes: FlowNode[] = []
  for (const n of doc.nodes) {
    const ch = charOf(n.entityId)
    nextNodes.push({
      id: n.id,
      type: 'character',
      position: { x: n.x, y: n.y },
      data: { entityId: n.entityId, name: ch?.name || '未知', role: ch?.role || '', hint: ch?.portraitHint },
    })
  }
  nodes.value = nextNodes
  const nextEdges: FlowEdge[] = []
  for (const e of doc.edges) {
    nextEdges.push({
      id: e.id,
      source: e.source,
      target: e.target,
      label: work.relations.find((r) => r.id === e.relationId)?.kind || '',
      data: { relationId: e.relationId },
    })
  }
  edges.value = nextEdges
  void nextTick(() => {
    hydrating.value = false
  })
}

watch(
  () => [work.page?.id, work.page?.canvasJson],
  () => hydrate(),
)

watch(
  () => work.midView,
  async (v) => {
    if (v !== 'canvas') return
    await nextTick()
    window.dispatchEvent(new Event('resize'))
  },
)

watch(
  () => work.characters.map((c) => `${c.id}:${c.name}:${c.role}`).join('|'),
  () => {
    nodes.value = nodes.value.map((n) => {
      const ch = charOf(String(n.data.entityId))
      if (!ch) return n
      return { ...n, data: { ...n.data, name: ch.name, role: ch.role, hint: ch.portraitHint } }
    })
  },
)

onMounted(() => {
  hydrate()
  ready.value = true
})

function onSel(payload: FlowNode[] | { nodes?: FlowNode[] }) {
  const sel = Array.isArray(payload) ? payload : payload.nodes || []
  citations.fromSelection(
    sel.map((n) => n.id),
    (nid) => {
      const node = nodes.value.find((n) => n.id === nid)
      const entityId = node?.data?.entityId as string | undefined
      const ch = entityId ? charOf(entityId) : undefined
      if (!ch) return null
      return { id: `char:${ch.id}`, kind: 'character', label: ch.name }
    },
  )
}

function onNodeClick(e: any) {
  const id = e?.node?.data?.entityId || e?.data?.entityId
  if (id) emit('jump', String(id))
}

async function onRelConnect(conn: { source?: string; target?: string }) {
  if (!conn.source || !conn.target || !work.bundle) return
  const src = nodes.value.find((n) => n.id === conn.source)
  const tgt = nodes.value.find((n) => n.id === conn.target)
  const fromId = src?.data?.entityId as string | undefined
  const toId = tgt?.data?.entityId as string | undefined
  if (!fromId || !toId) return
  const kind = window.prompt('关系类型（如：同僚 / 对立 / 暗恋）', '同僚')
  if (!kind) return
  const rel = await api.post<{ id: string; kind: string }>(`/api/v1/works/${work.bundle.id}/relations`, {
    fromId,
    toId,
    kind,
  })
  work.replaceRel({
    id: rel.id,
    workId: work.bundle.id,
    fromId,
    toId,
    kind: rel.kind,
    note: '',
  })
  edges.value = [
    ...edges.value,
    {
      id: `e-${rel.id}`,
      source: conn.source,
      target: conn.target,
      label: kind,
      data: { relationId: rel.id },
    },
  ]
  citations.upsert({ id: `rel:${rel.id}`, kind: 'relation', label: kind })
  scheduleSave()
}

function scheduleSave() {
  if (saveTimer.value) window.clearTimeout(saveTimer.value)
  saveTimer.value = window.setTimeout(() => {
    void persist()
  }, 700)
}

watch([nodes, edges], () => {
  if (ready.value && !hydrating.value) scheduleSave()
}, { deep: true })

async function persist() {
  const page = work.page
  if (!page) return
  const doc: CanvasDoc = {
    nodes: nodes.value.map((n) => ({
      id: n.id,
      entityId: n.data.entityId,
      kind: 'character',
      x: n.position.x,
      y: n.position.y,
    })),
    edges: edges.value.map((e) => ({
      id: e.id,
      relationId: (e.data?.relationId as string) || '',
      source: e.source,
      target: e.target,
    })),
  }
  await api.put(`/api/v1/pages/${page.id}/canvas`, doc)
  work.replacePage({ ...page, canvasJson: JSON.stringify(doc) })
}

defineExpose({
  addCharacter(entityId: string) {
    const ch = charOf(entityId)
    if (!ch) return
    if (nodes.value.some((n) => n.data.entityId === entityId)) return
    const n = nodes.value.length
    nodes.value = [
      ...nodes.value,
      {
        id: `n-${entityId}`,
        type: 'character',
        position: { x: 80 + (n % 5) * 200, y: 80 + Math.floor(n / 5) * 180 },
        data: { entityId, name: ch.name, role: ch.role, hint: ch.portraitHint },
      },
    ]
  },
})
</script>

<template>
  <div class="canvas-wrap" style="height: 100%">
    <VueFlow
      id="relation"
      v-model:nodes="nodes"
      v-model:edges="edges"
      :node-types="nodeTypes"
      :min-zoom="0.35"
      :max-zoom="1.8"
      :default-viewport="{ x: 40, y: 20, zoom: 0.95 }"
      :pan-on-drag="[1, 2]"
      :selection-on-drag="true"
      :delete-key-code="null"
      fit-view-on-init
      @selection-change="onSel"
      @connect="onRelConnect"
      @node-click="onNodeClick"
    >
      <Background pattern-color="#d9cbb6" :gap="28" />
      <Controls />
    </VueFlow>
  </div>
</template>
