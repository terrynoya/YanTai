<script setup lang="ts">
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import { VueFlow } from '@vue-flow/core'

type FlowNode = {
  id: string
  type?: string
  position: { x: number; y: number }
  data: { entityId: string; name: string; role: string; hint?: string; kindLabel?: string; entityKind: string }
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
import EventNode from './EventNode.vue'
import PlaceNode from './PlaceNode.vue'

const emit = defineEmits<{ jump: [characterId: string] }>()
const work = useWorkStore()
const citations = useCitationStore()

const nodes = ref<FlowNode[]>([])
const edges = ref<FlowEdge[]>([])
const nodeTypes = { character: CharacterNode, location: PlaceNode, event: EventNode } as any
const saveTimer = ref<number | null>(null)
const ready = ref(false)
const hydrating = ref(false)

watch(() => work.relations, (links) => {
  const labels = new Map(links.map(link => [link.id, link.kind]))
  for (const edge of edges.value) {
    const label = labels.get(edge.data?.relationId || '')
    if (label) edge.label = label
  }
})

function charOf(id: string): Character | undefined {
  return work.characters.find((c) => c.id === id)
}

function locOf(id: string) {
  return work.bundle?.locations?.find((l) => l.id === id)
}

function eventOf(id: string) {
  return work.bundle?.events?.find((e) => e.id === id)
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
    const kind = n.kind || 'character'
    if (kind === 'location') {
      const loc = locOf(n.entityId)
      nextNodes.push({
        id: n.id,
        type: 'location',
        position: { x: n.x, y: n.y },
        data: { entityId: n.entityId, name: loc?.name || '地点', role: '', kindLabel: '地点', entityKind: 'location' },
      })
      continue
    }
    if (kind === 'event') {
      const ev = eventOf(n.entityId)
      nextNodes.push({
        id: n.id,
        type: 'event',
        position: { x: n.x, y: n.y },
        data: {
          entityId: n.entityId,
          name: ev?.title || '事件',
          role: ev ? `第${ev.idx}章${ev.place ? ' · ' + ev.place : ''}` : '',
          kindLabel: '事件',
          entityKind: 'event',
        },
      })
      continue
    }
    const ch = charOf(n.entityId)
    nextNodes.push({
      id: n.id,
      type: 'character',
      position: { x: n.x, y: n.y },
      data: {
        entityId: n.entityId,
        name: ch?.name || '未知',
        role: ch?.role || '',
        hint: ch?.portraitHint,
        entityKind: 'character',
      },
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
      if (n.data.entityKind !== 'character') return n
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

function citeSelected(sel: FlowNode[]) {
  const charIds = new Set<string>()
  for (const n of sel) {
    const kind = n.data?.entityKind || 'character'
    const entityId = String(n.data?.entityId || '')
    if (!entityId) continue
    if (kind === 'location') {
      const loc = locOf(entityId)
      if (loc) citations.upsert({ id: `loc:${loc.id}`, kind: 'location', label: `地点·${loc.name}` })
      continue
    }
    if (kind === 'event') {
      const ev = eventOf(entityId)
      if (ev) citations.upsert({ id: `event:${ev.id}`, kind: 'event', label: `事件·${ev.title}` })
      continue
    }
    const ch = charOf(entityId)
    if (!ch) continue
    charIds.add(ch.id)
    citations.upsert({ id: `char:${ch.id}`, kind: 'character', label: ch.name })
  }
  if (charIds.size < 2) return
  for (const rel of work.relations) {
    if (!charIds.has(rel.fromId) || !charIds.has(rel.toId)) continue
    const a = charOf(rel.fromId)?.name || '?'
    const b = charOf(rel.toId)?.name || '?'
    citations.upsert({ id: `rel:${rel.id}`, kind: 'relation', label: `${a}→${b}·${rel.kind}` })
  }
}

function firstCharId(sel: FlowNode[]) {
  for (const n of sel) {
    const kind = n.data?.entityKind || 'character'
    const entityId = String(n.data?.entityId || '')
    if (kind === 'character' && entityId) return entityId
  }
  return ''
}

function onSel(payload: FlowNode[] | { nodes?: FlowNode[] }) {
  const sel = Array.isArray(payload) ? payload : payload.nodes || []
  citeSelected(sel)
  const cid = firstCharId(sel)
  if (cid) work.setFocusCast(cid)
}

function onNodeClick(e: any) {
  const kind = e?.node?.data?.entityKind || e?.data?.entityKind
  const id = e?.node?.data?.entityId || e?.data?.entityId
  if (kind === 'character' && id) work.setFocusCast(String(id))
  if (kind === 'location' && id) {
    const loc = locOf(String(id))
    if (loc) citations.upsert({ id: `loc:${loc.id}`, kind: 'location', label: `地点·${loc.name}` })
  }
  if (kind === 'event' && id) {
    const ev = eventOf(String(id))
    if (ev) citations.upsert({ id: `event:${ev.id}`, kind: 'event', label: `事件·${ev.title}` })
  }
}

function onNodeDblClick(e: any) {
  const kind = e?.node?.data?.entityKind || e?.data?.entityKind
  const id = e?.node?.data?.entityId || e?.data?.entityId
  if (kind === 'character' && id) emit('jump', String(id))
}

async function onRelConnect(conn: { source?: string; target?: string }) {
  if (!conn.source || !conn.target || !work.bundle) return
  const src = nodes.value.find((n) => n.id === conn.source)
  const tgt = nodes.value.find((n) => n.id === conn.target)
  if (src?.data.entityKind !== 'character' || tgt?.data.entityKind !== 'character') return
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
  const a = charOf(fromId)?.name || '?'
  const b = charOf(toId)?.name || '?'
  citations.upsert({ id: `rel:${rel.id}`, kind: 'relation', label: `${a}→${b}·${kind}` })
  scheduleSave()
}

function scheduleSave() {
  if (saveTimer.value) window.clearTimeout(saveTimer.value)
  const page = work.page
  saveTimer.value = window.setTimeout(() => {
    if (page) void persist(page)
  }, 700)
}

// Labels and selection are projections. Persist only the layout and linked IDs.
watch(() => JSON.stringify([
  nodes.value.map(n => [n.id,n.position.x,n.position.y]),
  edges.value.map(e => [e.id,e.source,e.target,e.data?.relationId]),
]), () => {
  if (ready.value && !hydrating.value) scheduleSave()
})

async function persist(page: NonNullable<typeof work.page>) {
  const doc: CanvasDoc = {
    nodes: nodes.value.map((n) => ({
      id: n.id,
      entityId: n.data.entityId,
      kind: n.data.entityKind || 'character',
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
  if (work.bundle?.id === page.workId) work.replacePage({ ...page, canvasJson: JSON.stringify(doc) })
}

function placeNode(entityId: string, kind: 'character' | 'location' | 'event') {
  if (nodes.value.some((n) => n.data.entityId === entityId && n.data.entityKind === kind)) return
  const n = nodes.value.length
  const pos = { x: 80 + (n % 5) * 200, y: 80 + Math.floor(n / 5) * 180 }
  if (kind === 'location') {
    const loc = locOf(entityId)
    if (!loc) return
    nodes.value = [
      ...nodes.value,
      {
        id: `loc-n-${entityId}`,
        type: 'location',
        position: pos,
        data: { entityId, name: loc.name, role: '', kindLabel: '地点', entityKind: 'location' },
      },
    ]
    citations.upsert({ id: `loc:${loc.id}`, kind: 'location', label: `地点·${loc.name}` })
    return
  }
  if (kind === 'event') {
    const ev = eventOf(entityId)
    if (!ev) return
    nodes.value = [
      ...nodes.value,
      {
        id: `ev-n-${entityId}`,
        type: 'event',
        position: pos,
        data: {
          entityId,
          name: ev.title,
          role: `第${ev.idx}章${ev.place ? ' · ' + ev.place : ''}`,
          kindLabel: '事件',
          entityKind: 'event',
        },
      },
    ]
    citations.upsert({ id: `event:${ev.id}`, kind: 'event', label: `事件·${ev.title}` })
    return
  }
  const ch = charOf(entityId)
  if (!ch) return
  nodes.value = [
    ...nodes.value,
    {
      id: `n-${entityId}`,
      type: 'character',
      position: pos,
      data: { entityId, name: ch.name, role: ch.role, hint: ch.portraitHint, entityKind: 'character' },
    },
  ]
}

defineExpose({
  addCharacter(entityId: string) {
    placeNode(entityId, 'character')
  },
  addLocation(entityId: string) {
    placeNode(entityId, 'location')
  },
  addEvent(entityId: string) {
    placeNode(entityId, 'event')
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
      @node-double-click="onNodeDblClick"
    >
      <Background pattern-color="#d9cbb6" :gap="28" />
      <Controls />
    </VueFlow>
  </div>
</template>
