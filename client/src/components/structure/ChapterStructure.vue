<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { ApiError, api } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type CastHit = { characterId: string; name: string; count?: number; offset?: number }

type Outline = {
  id: string
  chapterId: string
  idx: number
  title: string
  beat: string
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
}

const work = useWorkStore()
const citations = useCitationStore()
const items = ref<Outline[]>([])
const err = ref('')
const saving = ref('')
const conflict = ref<{
  outline: Outline
  removed: CastHit[]
  hint: string
} | null>(null)

async function load() {
  if (!work.bundle) return
  err.value = ''
  try {
    const res = await api.get<{ items: Outline[] }>(`/api/v1/works/${work.bundle.id}/outlines`)
    items.value = (res.items || []).map((o) => ({
      ...o,
      beat: o.beat || '',
      forbid: o.forbid || '',
      placeNames: o.placeNames || [],
      bodyCast: o.bodyCast || [],
      onlyInOutline: o.onlyInOutline || [],
      onlyInBody: o.onlyInBody || [],
    }))
  } catch (e: any) {
    err.value = e.message || String(e)
  }
}

function castIdsOf(o: Outline) {
  try {
    return (JSON.parse(o.castJson || '[]') as string[]) || []
  } catch {
    return [] as string[]
  }
}

function toggleCast(o: Outline, charId: string) {
  const set = new Set(castIdsOf(o))
  if (set.has(charId)) set.delete(charId)
  else set.add(charId)
  o.castJson = JSON.stringify([...set])
}

function bodyHit(o: Outline, charId: string) {
  return (o.bodyCast || []).find((h) => h.characterId === charId)
}

async function save(o: Outline, forceOutlineOnly = false) {
  if (!work.bundle) return
  saving.value = o.id
  err.value = ''
  try {
    const places = (o.placeNames || []).length
      ? o.placeNames
      : String((o as any)._placesText || '')
          .split(/[,，、\s]+/)
          .map((s) => s.trim())
          .filter(Boolean)
    const updated = await api.post<Outline>(`/api/v1/works/${work.bundle.id}/outlines`, {
      id: o.id,
      chapterId: o.chapterId,
      idx: o.idx,
      title: o.title,
      beat: o.beat,
      castIds: castIdsOf(o),
      placeNames: places,
      forbid: o.forbid,
      forceOutlineOnly,
    })
    const i = items.value.findIndex((x) => x.id === o.id)
    if (i >= 0) items.value[i] = { ...items.value[i], ...updated }
    conflict.value = null
  } catch (e: any) {
    if (e instanceof ApiError && e.code === 'OUTLINE_CAST_BODY_CONFLICT') {
      conflict.value = {
        outline: o,
        removed: (e.body?.removedInBody as CastHit[]) || [],
        hint: e.body?.hint || e.message,
      }
      return
    }
    err.value = e.message || String(e)
  } finally {
    saving.value = ''
  }
}

function forceSaveOutline() {
  if (!conflict.value) return
  void save(conflict.value.outline, true)
}

function openBodyFromConflict() {
  if (!conflict.value) return
  const o = conflict.value.outline
  const first = conflict.value.removed[0]
  conflict.value = null
  if (!o.chapterId) return
  work.chapterId = o.chapterId
  if (first) {
    const ch = work.characters.find((x) => x.id === first.characterId)
    work.jumpTo(o.chapterId, ch ? [ch.name] : [first.name], first.offset)
  } else {
    work.midView = 'write'
  }
}

function askAgentRewrite() {
  if (!conflict.value) return
  const o = conflict.value.outline
  const names = conflict.value.removed.map((h) => h.name).join('、')
  citeCast(o)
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

onMounted(load)
watch(() => work.bundle?.id, load)
watch(() => work.bundle?.chapters?.length, load)
watch(() => work.bundle?.appearances?.length, load)
</script>

<template>
  <div class="structure">
    <p v-if="err" class="err">{{ err }}</p>
    <p class="hint" style="padding: 8px 12px">
      先写一句话节拍与计划出场，再生成正文。章纲是作者意图，不自动改正文；有正文时会显示「已出场」事实。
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
          <button class="ghost" type="button" @click="askAgentRewrite">用 Agent 按新纲预览改写</button>
          <button class="ghost" type="button" @click="conflict = null">取消</button>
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
      <textarea v-model="o.beat" rows="2" placeholder="一句话节拍，例如：码头摊牌，文件袋仍未拆开" />

      <div class="hint" style="margin-top: 6px">计划出场（勾选增删）</div>
      <div class="cast-chips">
        <label
          v-for="ch in work.characters.filter((x) => x.status !== 'ignored')"
          :key="ch.id"
          class="hint"
          :title="bodyHit(o, ch.id) ? '正文已出场' : ''"
        >
          <input
            type="checkbox"
            :checked="castIdsOf(o).includes(ch.id)"
            @change="toggleCast(o, ch.id)"
          />
          {{ ch.name }}
          <em v-if="bodyHit(o, ch.id)" class="badge">正文</em>
        </label>
      </div>
      <button class="ghost" type="button" style="margin-top: 4px" @click="openCastDesk">+ 去角色台新建并回来勾选</button>

      <div v-if="o.hasBody" class="body-cast">
        <div class="hint">正文已出场（事实）</div>
        <div v-if="o.bodyCast?.length" class="cast-chips">
          <button
            v-for="h in o.bodyCast"
            :key="h.characterId"
            class="ghost appear-chip"
            type="button"
            @click="openWrite(o, h)"
          >
            {{ h.name }} ×{{ h.count || 0 }}
          </button>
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
          。生成可能按章纲带人，正文里仍有被移出角色的戏份。
        </p>
      </div>

      <input
        :value="(o.placeNames || []).join('、')"
        placeholder="计划地点，顿号分隔，例如：码头、储藏室"
        @input="o.placeNames = ($event.target as HTMLInputElement).value.split(/[,，、]/).map(s => s.trim()).filter(Boolean)"
      />
      <input v-model="o.forbid" placeholder="禁写项，例如：不可死人、不可公开身份" />
      <div class="form-row" style="margin-top: 8px">
        <button type="button" :disabled="saving === o.id" @click="save(o)">保存章纲</button>
        <button class="ghost" type="button" @click="citeCast(o)">计划出场进引用篮</button>
      </div>
    </div>
    <p v-if="!items.length" class="hint" style="padding: 12px">还没有章节。先在左栏新建或导入一章。</p>
  </div>
</template>
