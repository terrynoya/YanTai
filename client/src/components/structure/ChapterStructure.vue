<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ApiError, api, type Character } from '../../api'
import { useAgentStore } from '../../stores/agent'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type CastHit = { characterId: string; name: string; count?: number; offset?: number }

type Outline = {
  id: string
  chapterId: string
  idx: number
  title: string
  beat: string
  beats: string[]
  theme: string
  synopsis: string
  castJson: string
  placesJson: string
  forbid: string
  castNames: string[]
  placeNames: string[]
  chapterStatus: string
  hasBody: boolean
  bodyCast?: CastHit[]
  onlyInOutline?: CastHit[]
  onlyInBody?: CastHit[]
  castConflict?: boolean
  _beatDraft?: string
}

type SceneUnit = {
  id: string
  chapterId: string
  ord: number
  title: string
  summary: string
  beat: string
  tension: number
  tags: string[]
  castIds: string[]
  placeNames: string[]
  castNames?: string[]
  targetWords: number
  status: string
  bodyStart?: number
  bodyEnd?: number
  _expanded?: boolean
  _dirty?: boolean
}

const work = useWorkStore()
const agent = useAgentStore()
const citations = useCitationStore()
const items = ref<Outline[]>([])
const scenesByChapter = ref<Record<string, SceneUnit[]>>({})
const staleByChapter = ref<Record<string, boolean>>({})
const chapterWordsHint = ref(0)
const err = ref('')
const saving = ref('')
const sceneSaving = ref('')
const conflict = ref<{
  outline: Outline
  removed: CastHit[]
  hint: string
  snapshotCastJson: string
  pendingCastJson: string
} | null>(null)

const addForId = ref('')
const addQ = ref('')
const newName = ref('')
const newRole = ref('')
const creating = ref(false)

function scenesOf(chapterId: string) {
  return scenesByChapter.value[chapterId] || []
}

async function load() {
  if (!work.bundle) return
  err.value = ''
  try {
    const res = await api.get<{ items: Outline[] }>(`/api/v1/works/${work.bundle.id}/outlines`)
    items.value = (res.items || []).map((o) => {
      const beats = normalizeBeats(o.beats, o.beat)
      return {
        ...o,
        beat: o.beat || '',
        beats,
        theme: o.theme || '',
        synopsis: o.synopsis || '',
        forbid: o.forbid || '',
        placeNames: o.placeNames || [],
        bodyCast: o.bodyCast || [],
        onlyInOutline: o.onlyInOutline || [],
        onlyInBody: o.onlyInBody || [],
        _beatDraft: '',
      }
    })
  } catch (e: any) {
    err.value = e.message || String(e)
    return
  }
  try {
    const sceneRes = await api.get<{
      items: SceneUnit[]
      chapterWords?: number
      staleByChapter?: Record<string, boolean>
    }>(`/api/v1/works/${work.bundle.id}/scenes`)
    chapterWordsHint.value = sceneRes.chapterWords || 0
    staleByChapter.value = sceneRes.staleByChapter || {}
    const prevExpand: Record<string, boolean> = {}
    for (const list of Object.values(scenesByChapter.value)) {
      for (const s of list) {
        if (s._expanded) prevExpand[s.id] = true
      }
    }
    const grouped: Record<string, SceneUnit[]> = {}
    for (const s of sceneRes.items || []) {
      const row: SceneUnit = {
        ...s,
        title: s.title || '',
        summary: s.summary || '',
        beat: s.beat || '',
        tension: s.tension || 0,
        tags: s.tags || [],
        castIds: s.castIds || [],
        placeNames: s.placeNames || [],
        targetWords: s.targetWords || 0,
        status: s.status || 'draft',
        bodyStart: s.bodyStart || 0,
        bodyEnd: s.bodyEnd || 0,
        _expanded: !!prevExpand[s.id],
        _dirty: false,
      }
      if (!grouped[s.chapterId]) grouped[s.chapterId] = []
      grouped[s.chapterId].push(row)
    }
    for (const cid of Object.keys(grouped)) {
      grouped[cid].sort((a, b) => a.ord - b.ord)
    }
    scenesByChapter.value = grouped
  } catch (e: any) {
    // 章纲仍可用；场景接口未部署时不整页清空
    err.value = e.message || String(e)
    scenesByChapter.value = {}
    staleByChapter.value = {}
  }
}

function castIdsOf(o: Outline) {
  try {
    return (JSON.parse(o.castJson || '[]') as string[]) || []
  } catch {
    return [] as string[]
  }
}

function plannedChars(o: Outline) {
  const ids = castIdsOf(o)
  return ids
    .map((id) => work.characters.find((c) => c.id === id))
    .filter((c): c is Character => !!c && c.status !== 'ignored')
}

function bodyHit(o: Outline, charId: string) {
  return (o.bodyCast || []).find((h) => h.characterId === charId)
}

function candidates(o: Outline) {
  const have = new Set(castIdsOf(o))
  const q = addQ.value.trim()
  return work.characters
    .filter((c) => c.status !== 'ignored' && !have.has(c.id))
    .filter((c) => !q || c.name.includes(q) || (c.role || '').includes(q))
}

function placeNamesOf(o: Outline) {
  if ((o.placeNames || []).length) return o.placeNames
  return []
}

function normalizeBeats(beats?: string[], beat?: string) {
  const fromArr = (beats || []).map((s) => s.trim()).filter(Boolean)
  if (fromArr.length) return fromArr
  const raw = (beat || '').trim()
  if (!raw) return [] as string[]
  if (raw.includes('\n')) {
    return raw
      .split('\n')
      .map((s) => s.replace(/^\s*(\d+[\.\)、．]|\-\s+|•\s+|\*\s+)\s*/, '').trim())
      .filter(Boolean)
  }
  if (raw.includes(' → ')) {
    return raw
      .split(' → ')
      .map((s) => s.trim())
      .filter(Boolean)
  }
  return [raw]
}

function addBeatItem(o: Outline) {
  const text = (o._beatDraft || '').trim()
  if (!text) return
  if (!o.beats) o.beats = []
  o.beats.push(text)
  o._beatDraft = ''
  o.beat = o.beats.join(' → ')
}

function removeBeatItem(o: Outline, index: number) {
  o.beats.splice(index, 1)
  o.beat = o.beats.join(' → ')
}

function onBeatEdit(o: Outline) {
  o.beats = (o.beats || []).map((s) => s.trim()).filter(Boolean)
  o.beat = o.beats.join(' → ')
}

async function save(o: Outline, forceOutlineOnly = false) {
  if (!work.bundle) return
  if ((o._beatDraft || '').trim()) addBeatItem(o)
  onBeatEdit(o)
  saving.value = o.id
  err.value = ''
  try {
    const updated = await api.post<Outline>(`/api/v1/works/${work.bundle.id}/outlines`, {
      id: o.id,
      chapterId: o.chapterId,
      idx: o.idx,
      title: o.title,
      beats: o.beats || [],
      beat: o.beat,
      theme: o.theme,
      synopsis: o.synopsis,
      castIds: castIdsOf(o),
      placeNames: placeNamesOf(o),
      forbid: o.forbid,
      forceOutlineOnly,
    })
    const i = items.value.findIndex((x) => x.id === o.id)
    if (i >= 0) {
      items.value[i] = {
        ...items.value[i],
        ...updated,
        beats: normalizeBeats(updated.beats, updated.beat),
        _beatDraft: '',
      }
    }
    conflict.value = null
  } catch (e: any) {
    if (e instanceof ApiError && e.code === 'OUTLINE_CAST_BODY_CONFLICT') {
      conflict.value = {
        outline: o,
        removed: (e.body?.removedInBody as CastHit[]) || [],
        hint: e.body?.hint || e.message,
        snapshotCastJson: conflict.value?.snapshotCastJson || o.castJson,
        pendingCastJson: o.castJson,
      }
      return
    }
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

function removeCast(o: Outline, charId: string) {
  const hit = bodyHit(o, charId)
  const before = o.castJson
  const next = castIdsOf(o).filter((id) => id !== charId)
  const pending = JSON.stringify(next)
  if (hit) {
    conflict.value = {
      outline: o,
      removed: [hit],
      hint: '从章纲去掉不会自动改正文。可选：仍只改章纲、打开正文删改，或用 Agent 按新纲改写。',
      snapshotCastJson: before,
      pendingCastJson: pending,
    }
    return
  }
  o.castJson = pending
}

function addCast(o: Outline, charId: string) {
  const set = new Set(castIdsOf(o))
  if (set.has(charId)) return
  set.add(charId)
  o.castJson = JSON.stringify([...set])
  addQ.value = ''
}

function addFromBody(o: Outline, hit: CastHit) {
  addCast(o, hit.characterId)
}

async function createAndAdd(o: Outline) {
  if (!work.bundle || !newName.value.trim()) return
  creating.value = true
  try {
    const ch = await api.post<Character>(`/api/v1/works/${work.bundle.id}/characters`, {
      name: newName.value.trim(),
      role: newRole.value.trim(),
      bio: '',
    })
    work.replaceChar(ch)
    newName.value = ''
    newRole.value = ''
    addCast(o, ch.id)
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    creating.value = false
  }
}

function forceSaveOutline() {
  if (!conflict.value) return
  const o = conflict.value.outline
  o.castJson = conflict.value.pendingCastJson
  void save(o, true)
}

function cancelConflict() {
  if (!conflict.value) return
  conflict.value.outline.castJson = conflict.value.snapshotCastJson
  conflict.value = null
}

function openBodyFromConflict() {
  if (!conflict.value) return
  const o = conflict.value.outline
  const first = conflict.value.removed[0]
  o.castJson = conflict.value.snapshotCastJson
  conflict.value = null
  if (!o.chapterId) return
  if (first) {
    const ch = work.characters.find((x) => x.id === first.characterId)
    work.jumpTo(o.chapterId, ch ? [ch.name] : [first.name], first.offset)
  } else {
    work.chapterId = o.chapterId
    work.midView = 'write'
  }
}

function askAgentRewrite() {
  if (!conflict.value) return
  const o = conflict.value.outline
  const removed = [...conflict.value.removed]
  const names = removed.map((h) => h.name).join('、')
  o.castJson = conflict.value.snapshotCastJson
  for (const id of castIdsOf(o)) {
    const ch = work.characters.find((x) => x.id === id)
    if (ch) citations.upsert({ id: `char:${ch.id}`, kind: 'character', label: ch.name })
  }
  citations.upsert({
    id: `chapter:${o.chapterId}`,
    kind: 'chapter',
    label: `第${o.idx}章·${o.title || '本章'}`,
  })
  conflict.value = null
  work.chapterId = o.chapterId
  work.midView = 'write'
  err.value = `已把第${o.idx}章与计划出场放入引用篮。可在 Agent 中指示：按新章纲改写，减少或删除 ${names} 的戏份（草稿待采纳后再写入）。`
}

function openWrite(o: Outline, hit?: CastHit) {
  if (!o.chapterId) return
  if (hit) {
    const ch = work.characters.find((x) => x.id === hit.characterId)
    work.jumpTo(o.chapterId, ch ? [ch.name] : [hit.name], hit.offset)
    return
  }
  work.chapterId = o.chapterId
  work.midView = 'write'
}

function citeCast(o: Outline) {
  for (const id of castIdsOf(o)) {
    const ch = work.characters.find((x) => x.id === id)
    if (ch) citations.upsert({ id: `char:${ch.id}`, kind: 'character', label: ch.name })
  }
}

function openCastDesk() {
  work.midView = 'cast'
}

function summaryHint(s: SceneUnit) {
  const n = (s.summary || '').trim().length
  if (n === 0) return '摘要为空'
  if (n < 40) return `摘要偏稀（${n} 字）`
  if (n > 200) return `摘要偏长（${n} 字）`
  return `${n} 字`
}

async function addScene(o: Outline) {
  if (!work.bundle || !o.chapterId) return
  sceneSaving.value = o.chapterId
  err.value = ''
  try {
    const created = await api.post<SceneUnit>(`/api/v1/works/${work.bundle.id}/scenes`, {
      chapterId: o.chapterId,
      title: `场景${scenesOf(o.chapterId).length + 1}`,
      summary: '',
      status: 'draft',
      tags: [],
      castIds: [],
      placeNames: [],
    })
    const list = [...scenesOf(o.chapterId), { ...created, tags: created.tags || [], castIds: created.castIds || [], placeNames: created.placeNames || [], _expanded: true, _dirty: false }]
    scenesByChapter.value = { ...scenesByChapter.value, [o.chapterId]: list }
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    sceneSaving.value = ''
  }
}

async function saveScene(s: SceneUnit) {
  if (!work.bundle) return
  sceneSaving.value = s.id
  err.value = ''
  try {
    const updated = await api.post<SceneUnit>(`/api/v1/works/${work.bundle.id}/scenes`, {
      id: s.id,
      chapterId: s.chapterId,
      title: s.title,
      summary: s.summary,
      beat: s.beat,
      tension: s.tension || 0,
      tags: s.tags || [],
      castIds: s.castIds || [],
      placeNames: s.placeNames || [],
      targetWords: s.targetWords || 0,
      status: s.status || 'draft',
      ord: s.ord,
    })
    const list = scenesOf(s.chapterId).map((x) =>
      x.id === s.id
        ? {
            ...x,
            ...updated,
            tags: updated.tags || [],
            castIds: updated.castIds || [],
            placeNames: updated.placeNames || [],
            _expanded: x._expanded,
            _dirty: false,
          }
        : x,
    )
    scenesByChapter.value = { ...scenesByChapter.value, [s.chapterId]: list }
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    sceneSaving.value = ''
  }
}

async function removeScene(s: SceneUnit) {
  if (!work.bundle) return
  if (s.status === 'locked') {
    err.value = '场景已锁定，请先解锁再删'
    return
  }
  sceneSaving.value = s.id
  err.value = ''
  try {
    await api.delete(`/api/v1/scenes/${s.id}`)
    const list = scenesOf(s.chapterId)
      .filter((x) => x.id !== s.id)
      .map((x, i) => ({ ...x, ord: i }))
    scenesByChapter.value = { ...scenesByChapter.value, [s.chapterId]: list }
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    sceneSaving.value = ''
  }
}

async function moveScene(s: SceneUnit, dir: -1 | 1) {
  if (!work.bundle) return
  const list = [...scenesOf(s.chapterId)]
  const i = list.findIndex((x) => x.id === s.id)
  const j = i + dir
  if (i < 0 || j < 0 || j >= list.length) return
  const tmp = list[i]
  list[i] = list[j]
  list[j] = tmp
  const ids = list.map((x) => x.id)
  sceneSaving.value = s.chapterId
  err.value = ''
  try {
    const res = await api.post<{ items: SceneUnit[] }>(`/api/v1/works/${work.bundle.id}/scenes/reorder`, {
      chapterId: s.chapterId,
      ids,
    })
    const next = (res.items || []).map((row, idx) => {
      const prev = list.find((x) => x.id === row.id)
      return {
        ...row,
        tags: row.tags || [],
        castIds: row.castIds || [],
        placeNames: row.placeNames || [],
        ord: idx,
        _expanded: prev?._expanded,
        _dirty: false,
      }
    })
    scenesByChapter.value = { ...scenesByChapter.value, [s.chapterId]: next }
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    sceneSaving.value = ''
  }
}

function markSceneDirty(s: SceneUnit) {
  s._dirty = true
}

function askAgentPlanScenes(o: Outline) {
  const n = scenesOf(o.chapterId).length
  const tip =
    n > 0
      ? `按第${o.idx}章章纲，把场景链重规划为 4～6 场（用 plan_scenes 整表替换）。每场 title 短、summary 写具体事件 80～200 字。`
      : `按第${o.idx}章章纲，用 plan_scenes 拆成 4～6 场场景链。每场 title 短、summary 写具体事件 80～200 字。`
  if (o.chapterId) {
    work.chapterId = o.chapterId
    citations.upsert({
      id: `chapter:${o.chapterId}`,
      kind: 'chapter',
      label: `第${o.idx}章·${o.title || '本章'}`,
    })
  }
  agent.prefillInstruction(tip)
}

function draftChapter(o: Outline) {
  if (!o.chapterId) {
    err.value = '本章尚未绑定正文，请先在左栏选中或新建章节'
    return
  }
  if (agent.running) {
    err.value = 'Agent 正在执行，请稍后再起草'
    return
  }
  if (o.chapterStatus === 'confirmed') {
    err.value = '本章已确认。请先在正文页「重开修改」再起草。'
    return
  }
  work.chapterId = o.chapterId
  work.midView = 'write'
  for (const id of castIdsOf(o)) {
    const ch = work.characters.find((x) => x.id === id)
    if (ch) citations.upsert({ id: `char:${ch.id}`, kind: 'character', label: ch.name })
  }
  citations.upsert({
    id: `chapter:${o.chapterId}`,
    kind: 'chapter',
    label: `第${o.idx}章·${o.title || '本章'}`,
  })
  const n = scenesOf(o.chapterId).length
  const tip =
    n > 0
      ? `按第${o.idx}章章纲与场景链（${n} 场）起草正文，必须调用 draft_chapter_body；情节按场景顺序展开。`
      : `按第${o.idx}章章纲起草正文，必须调用 draft_chapter_body。（尚无场景链，控文偏弱；可先拆场再写）`
  agent.requestDraft(tip)
}

async function allocateWords(o: Outline, mode: 'tension' | 'equal' = 'tension') {
  if (!work.bundle || !o.chapterId) return
  sceneSaving.value = o.chapterId
  err.value = ''
  try {
    const res = await api.post<{ items: SceneUnit[]; chapterWords: number }>(
      `/api/v1/works/${work.bundle.id}/scenes/allocate`,
      { chapterId: o.chapterId, mode },
    )
    chapterWordsHint.value = res.chapterWords || chapterWordsHint.value
    const list = (res.items || []).map((row) => {
      const prev = scenesOf(o.chapterId).find((x) => x.id === row.id)
      return {
        ...row,
        tags: row.tags || [],
        castIds: row.castIds || [],
        placeNames: row.placeNames || [],
        _expanded: prev?._expanded,
        _dirty: false,
      }
    })
    scenesByChapter.value = { ...scenesByChapter.value, [o.chapterId]: list }
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    sceneSaving.value = ''
  }
}

async function ackStale(o: Outline) {
  if (!work.bundle || !o.chapterId) return
  try {
    await api.post(`/api/v1/works/${work.bundle.id}/scenes/ack-stale`, { chapterId: o.chapterId })
    staleByChapter.value = { ...staleByChapter.value, [o.chapterId]: false }
  } catch (e: any) {
    err.value = e.message || String(e)
  }
}

function draftOneScene(o: Outline, s: SceneUnit) {
  if (!o.chapterId || agent.running || o.chapterStatus === 'confirmed') return
  work.chapterId = o.chapterId
  work.midView = 'write'
  citations.upsert({
    id: `chapter:${o.chapterId}`,
    kind: 'chapter',
    label: `第${o.idx}章·${o.title || '本章'}`,
  })
  agent.requestDraft(
    `只重写第${o.idx}章场景「${s.title}」（sceneId=${s.id}），必须调用 draft_scene_body；目标约 ${s.targetWords || 800} 字。`,
  )
}

function enrichOneScene(o: Outline, s: SceneUnit) {
  if (!o.chapterId || agent.running) return
  work.chapterId = o.chapterId
  agent.requestDraft(
    `用 enrich_scene 丰富第${o.idx}章场景「${s.title}」（sceneId=${s.id}）：摘要写具体事件 120–200 字，并补节拍与标签。不要写正文。`,
  )
}

function bridgeAfter(o: Outline, s: SceneUnit) {
  if (!o.chapterId || agent.running) return
  work.chapterId = o.chapterId
  agent.requestDraft(
    `在第${o.idx}章场景「${s.title}」之后插入过渡场，调用 bridge_scenes，afterSceneId=${s.id}。`,
  )
}

const addTarget = computed(() => items.value.find((x) => x.id === addForId.value) || null)

function openAdd(o: Outline) {
  addForId.value = o.id
  addQ.value = ''
  newName.value = ''
  newRole.value = ''
}

function closeAdd() {
  addForId.value = ''
  addQ.value = ''
  newName.value = ''
  newRole.value = ''
}

function onAddKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && addForId.value) closeAdd()
}

onMounted(() => {
  load()
  window.addEventListener('keydown', onAddKey)
})
onUnmounted(() => window.removeEventListener('keydown', onAddKey))
watch(() => work.bundle?.id, load)
watch(() => work.bundle?.chapters?.length, load)
watch(() => work.bundle?.appearances?.length, load)
watch(() => agent.contentRev, load)
watch(
  () => work.midView,
  (v) => {
    if (v === 'structure') void load()
  },
)
</script>

<template>
  <div class="structure">
    <p v-if="err" class="err">{{ err }}</p>
    <p class="hint" style="padding: 8px 12px">
      章纲管本章总览；下方<strong>场景链</strong>是中间层（少字控多字）。起草正文会注入有序场景表。改场景不改正文。
      <a href="#" @click.prevent="openCastDesk">打开角色台</a>
    </p>

    <div v-if="conflict" class="conflict-modal">
      <div class="conflict-card">
        <strong>章纲与正文出场冲突</strong>
        <p>
          {{ conflict.removed.map((h) => `${h.name}（约 ${h.count || 0} 次）`).join('、') }}
          已在本章正文出场。从章纲去掉不会自动改正文。
        </p>
        <p class="hint">{{ conflict.hint }}</p>
        <div class="form-row" style="flex-wrap: wrap; gap: 8px">
          <button type="button" @click="forceSaveOutline">仍只改章纲</button>
          <button class="ghost" type="button" @click="openBodyFromConflict">打开正文删改</button>
          <button class="ghost" type="button" @click="askAgentRewrite">用 Agent 按新纲改写</button>
          <button class="ghost" type="button" @click="cancelConflict">取消</button>
        </div>
      </div>
    </div>

    <div v-for="o in items" :key="o.id" class="outline-card" :class="{ warn: o.castConflict }">
      <div class="outline-head">
        <strong>第{{ o.idx }}章 · {{ o.title || '未命名' }}</strong>
        <small>
          {{ o.chapterStatus === 'confirmed' ? '确认稿' : o.hasBody ? '有草稿' : '无正文' }}
          ·
          <a href="#" @click.prevent="openWrite(o)">打开正文</a>
        </small>
      </div>
      <div class="hint" style="margin-top: 4px">钩子条目（按故事顺序）</div>
      <div class="beat-list">
        <div v-for="(b, bi) in o.beats" :key="o.id + '-b-' + bi" class="beat-row">
          <span class="beat-idx">{{ bi + 1 }}</span>
          <input v-model="o.beats[bi]" placeholder="本条钩子" @change="onBeatEdit(o)" />
          <button
            type="button"
            class="cast-x"
            :aria-label="'删除钩子 ' + (bi + 1)"
            @click="removeBeatItem(o, bi)"
          >
            ×
          </button>
        </div>
        <div class="beat-row beat-add-row">
          <span class="beat-idx">+</span>
          <input
            v-model="o._beatDraft"
            placeholder="输入新钩子后回车或点添加"
            @keydown.enter.prevent="addBeatItem(o)"
          />
          <button type="button" class="ghost appear-chip" :disabled="!(o._beatDraft || '').trim()" @click="addBeatItem(o)">
            添加
          </button>
        </div>
        <p v-if="!o.beats?.length" class="hint" style="margin: 4px 0 0">还没有钩子。在下方输入后添加，例如：码头摊牌，文件袋仍未拆开</p>
      </div>
      <div class="hint" style="margin-top: 8px">本章主题</div>
      <input v-model="o.theme" placeholder="可选：本章要立住的情绪、命题或信息差" />
      <div class="hint" style="margin-top: 8px">完整提纲（流程 / 分场 / 写作思路）</div>
      <textarea
        v-model="o.synopsis"
        rows="8"
        placeholder="分场或节拍列表、故事流程、写作思路。例如：&#10;1. 写字楼整理报建资料&#10;2. 日期/档案异常，周正压下&#10;3. 旧城区核对门牌，赵铁生漏话&#10;4. 与林晚短暂交锋&#10;5. 收束：照片被删与未知来电"
      />

      <div class="hint" style="margin-top: 8px">计划出场</div>
      <div class="cast-tag-row">
        <span
          v-for="ch in plannedChars(o)"
          :key="ch.id"
          class="cast-tag"
          :class="{ inbody: !!bodyHit(o, ch.id) }"
        >
          {{ ch.name }}
          <em v-if="bodyHit(o, ch.id)" class="badge">文</em>
          <button
            type="button"
            class="cast-x"
            :disabled="saving === o.id"
            :aria-label="'移除 ' + ch.name"
            @click="removeCast(o, ch.id)"
          >
            ×
          </button>
        </span>
        <button class="cast-add" type="button" title="加入出场" @click="openAdd(o)">+</button>
      </div>

      <div v-if="o.hasBody" class="body-cast">
        <div class="hint">正文已出场（事实）</div>
        <div v-if="o.bodyCast?.length" class="cast-tag-row">
          <span v-for="h in o.bodyCast" :key="h.characterId" class="cast-tag readonly">
            <button type="button" class="linkish" @click="openWrite(o, h)">
              {{ h.name }} ×{{ h.count || 0 }}
            </button>
            <button
              v-if="!castIdsOf(o).includes(h.characterId)"
              type="button"
              class="ghost appear-chip"
              @click="addFromBody(o, h)"
            >
              未进纲 · 加入计划
            </button>
          </span>
        </div>
        <p v-else class="hint">有正文但尚未索引到角色名（确认章后会更新出场）。</p>
        <p v-if="o.castConflict" class="err" style="margin-top: 6px">
          章纲与正文出场不一致
          <template v-if="o.onlyInOutline?.length">
            · 仅在纲：{{ o.onlyInOutline.map((h) => h.name).join('、') }}
          </template>
          <template v-if="o.onlyInBody?.length">
            · 仅在文：{{ o.onlyInBody.map((h) => h.name).join('、') }}
          </template>
        </p>
      </div>

      <input
        :value="(o.placeNames || []).join('、')"
        placeholder="计划地点，顿号分隔，例如：码头、储藏室"
        @input="o.placeNames = ($event.target as HTMLInputElement).value.split(/[,，、]/).map(s => s.trim()).filter(Boolean)"
      />
      <input v-model="o.forbid" placeholder="禁写项，例如：不可死人、不可公开身份" />
      <div class="form-row" style="margin-top: 8px; flex-wrap: wrap; gap: 8px">
        <button type="button" :disabled="saving === o.id" @click="save(o)">保存章纲</button>
        <button
          type="button"
          :disabled="!o.chapterId || agent.running || o.chapterStatus === 'confirmed'"
          title="按章纲与场景链起草正文草稿（待采纳）"
          @click="draftChapter(o)"
        >
          {{ agent.running ? '起草中…' : '起草正文' }}
        </button>
        <button class="ghost" type="button" @click="citeCast(o)">计划出场进引用篮</button>
      </div>

      <div class="scene-chain">
        <div
          v-if="o.chapterId && staleByChapter[o.chapterId]"
          class="scene-stale"
          role="status"
        >
          <strong>场景链已更新</strong>
          <span>正文仍是旧结构，不会自动改稿。</span>
          <button type="button" class="ghost" :disabled="agent.running" @click="draftChapter(o)">整章重起草</button>
          <button type="button" class="ghost" @click="ackStale(o)">忽略</button>
        </div>
        <div class="scene-chain-head">
          <strong>场景链</strong>
          <small v-if="scenesOf(o.chapterId).length">
            {{ scenesOf(o.chapterId).length }} 场 · 顺序=正文序
            <template v-if="chapterWordsHint"> · 章约 {{ chapterWordsHint }} 字</template>
          </small>
          <small v-else class="warn-hint">尚未拆场，起草控文偏弱</small>
          <span style="flex: 1" />
          <button
            class="ghost"
            type="button"
            :disabled="!o.chapterId || !scenesOf(o.chapterId).length || sceneSaving === o.chapterId"
            title="按张力加权分配各场目标字数"
            @click="allocateWords(o, 'tension')"
          >
            分配字数
          </button>
          <button
            class="ghost"
            type="button"
            :disabled="!o.chapterId || sceneSaving === o.chapterId"
            @click="askAgentPlanScenes(o)"
          >
            Agent 拆场
          </button>
          <button
            class="ghost"
            type="button"
            :disabled="!o.chapterId || sceneSaving === o.chapterId"
            @click="addScene(o)"
          >
            + 场景
          </button>
        </div>
        <div
          v-for="(s, si) in scenesOf(o.chapterId)"
          :key="s.id"
          class="scene-row"
          :class="{ locked: s.status === 'locked', thin: (s.summary || '').trim().length > 0 && (s.summary || '').trim().length < 40 }"
        >
          <div class="scene-row-head">
            <span class="beat-idx">{{ si + 1 }}</span>
            <input
              v-model="s.title"
              class="scene-title"
              placeholder="场景短名"
              :disabled="s.status === 'locked'"
              @input="markSceneDirty(s)"
            />
            <button class="ghost" type="button" title="上移" :disabled="si === 0" @click="moveScene(s, -1)">↑</button>
            <button
              class="ghost"
              type="button"
              title="下移"
              :disabled="si >= scenesOf(o.chapterId).length - 1"
              @click="moveScene(s, 1)"
            >
              ↓
            </button>
            <button class="ghost" type="button" @click="s._expanded = !s._expanded">
              {{ s._expanded ? '收起' : '展开' }}
            </button>
            <button
              type="button"
              class="cast-x"
              :disabled="sceneSaving === s.id || s.status === 'locked'"
              :aria-label="'删除场景 ' + (si + 1)"
              @click="removeScene(s)"
            >
              ×
            </button>
          </div>
          <template v-if="s._expanded">
            <textarea
              v-model="s.summary"
              rows="3"
              placeholder="本场发生什么（建议 80–200 字，越具体正文越准）"
              :disabled="s.status === 'locked'"
              @input="markSceneDirty(s)"
            />
            <div class="scene-meta">
              <input
                v-model="s.beat"
                placeholder="节拍，如：冲突升级"
                :disabled="s.status === 'locked'"
                @input="markSceneDirty(s)"
              />
              <label class="scene-tension">
                张力
                <select v-model.number="s.tension" :disabled="s.status === 'locked'" @change="markSceneDirty(s)">
                  <option :value="0">—</option>
                  <option :value="1">1</option>
                  <option :value="2">2</option>
                  <option :value="3">3</option>
                  <option :value="4">4</option>
                  <option :value="5">5</option>
                </select>
              </label>
              <label class="scene-words">
                目标字数
                <input
                  v-model.number="s.targetWords"
                  type="number"
                  min="0"
                  step="100"
                  style="width: 72px"
                  :disabled="s.status === 'locked'"
                  @input="markSceneDirty(s)"
                />
              </label>
              <label class="scene-status">
                <select v-model="s.status" @change="markSceneDirty(s)">
                  <option value="draft">草稿</option>
                  <option value="ready">就绪</option>
                  <option value="locked">锁定</option>
                </select>
              </label>
              <span class="hint">{{ summaryHint(s) }}</span>
            </div>
            <div class="form-row" style="margin-top: 6px; flex-wrap: wrap; gap: 6px">
              <button type="button" :disabled="sceneSaving === s.id || !s._dirty" @click="saveScene(s)">
                保存场景
              </button>
              <button
                class="ghost"
                type="button"
                :disabled="agent.running || s.status === 'locked'"
                @click="enrichOneScene(o, s)"
              >
                丰富
              </button>
              <button
                class="ghost"
                type="button"
                :disabled="agent.running || o.chapterStatus === 'confirmed'"
                @click="draftOneScene(o, s)"
              >
                起草本场
              </button>
              <button
                class="ghost"
                type="button"
                :disabled="agent.running"
                title="在本场之后插入过渡场景"
                @click="bridgeAfter(o, s)"
              >
                后插过渡
              </button>
            </div>
          </template>
          <p v-else class="scene-preview hint">
            {{ (s.summary || '').trim() ? (s.summary.length > 80 ? s.summary.slice(0, 80) + '…' : s.summary) : '（无摘要）' }}
          </p>
        </div>
      </div>
    </div>
    <p v-if="!items.length" class="hint" style="padding: 12px">还没有章节。先在左栏新建或导入一章。</p>

    <div
      v-if="addTarget"
      class="cast-add-modal"
      role="dialog"
      aria-modal="true"
      aria-labelledby="cast-add-title"
      @click.self="closeAdd"
    >
      <div class="cast-add-card">
        <div class="cast-add-head">
          <strong id="cast-add-title">加入出场 · 第{{ addTarget.idx }}章</strong>
          <button class="ghost" type="button" @click="closeAdd">关闭</button>
        </div>
        <input v-model="addQ" autofocus placeholder="搜索角色库…" />
        <div class="cast-picker-list">
          <button
            v-for="ch in candidates(addTarget)"
            :key="ch.id"
            type="button"
            class="ghost"
            @click="addCast(addTarget, ch.id)"
          >
            {{ ch.name }}
            <small v-if="ch.role"> · {{ ch.role }}</small>
          </button>
          <p v-if="!candidates(addTarget).length" class="hint">没有可加入的角色</p>
        </div>
        <div class="hint" style="margin-top: 12px">或新建角色并加入本章</div>
        <div class="form-row" style="margin-top: 6px; flex-wrap: wrap">
          <input v-model="newName" placeholder="新建姓名" style="flex: 1; min-width: 100px" />
          <input v-model="newRole" placeholder="身份" style="flex: 1; min-width: 80px" />
          <button
            type="button"
            :disabled="creating || !newName.trim()"
            @click="createAndAdd(addTarget)"
          >
            新建并加入
          </button>
        </div>
        <div class="form-row" style="margin-top: 14px; justify-content: flex-end">
          <button type="button" @click="closeAdd">完成</button>
        </div>
      </div>
    </div>
  </div>
</template>
