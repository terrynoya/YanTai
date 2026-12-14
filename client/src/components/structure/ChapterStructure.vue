<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ApiError, api, type Character } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

type CastHit = { characterId: string; name: string; count?: number; offset?: number }

type Outline = {
  id: string
  chapterId: string
  idx: number
  title: string
  beat: string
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
  snapshotCastJson: string
  pendingCastJson: string
} | null>(null)

const addForId = ref('')
const addQ = ref('')
const newName = ref('')
const newRole = ref('')
const creating = ref(false)

async function load() {
  if (!work.bundle) return
  err.value = ''
  try {
    const res = await api.get<{ items: Outline[] }>(`/api/v1/works/${work.bundle.id}/outlines`)
    items.value = (res.items || []).map((o) => ({
      ...o,
      beat: o.beat || '',
      theme: o.theme || '',
      synopsis: o.synopsis || '',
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

async function save(o: Outline, forceOutlineOnly = false) {
  if (!work.bundle) return
  saving.value = o.id
  err.value = ''
  try {
    const updated = await api.post<Outline>(`/api/v1/works/${work.bundle.id}/outlines`, {
      id: o.id,
      chapterId: o.chapterId,
      idx: o.idx,
      title: o.title,
      beat: o.beat,
      theme: o.theme,
      synopsis: o.synopsis,
      castIds: castIdsOf(o),
      placeNames: placeNamesOf(o),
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
</script>

<template>
  <div class="structure">
    <p v-if="err" class="err">{{ err }}</p>
    <p class="hint" style="padding: 8px 12px">
      章纲是完整提纲：一句话钩子 + 主题 + 分场流程/写作思路，不看正文也应能看懂本章。出场用标签 × / +；改完点「保存章纲」。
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
      <div class="hint" style="margin-top: 4px">一句话钩子</div>
      <textarea v-model="o.beat" rows="2" placeholder="例如：码头摊牌，文件袋仍未拆开" />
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
      <div class="form-row" style="margin-top: 8px">
        <button type="button" :disabled="saving === o.id" @click="save(o)">保存章纲</button>
        <button class="ghost" type="button" @click="citeCast(o)">计划出场进引用篮</button>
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
