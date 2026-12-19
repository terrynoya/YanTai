<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import RelationHistory from './RelationHistory.vue'
import { projectCast, type Scope } from './relations'
import { api, type Character } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

const emit = defineEmits<{
  chapter: [id: string]
  newPage: []
  changed: []
  drop: [id: string]
  jump: [ch: Character, chapterId?: string]
}>()

const work = useWorkStore()
const citations = useCitationStore()

const tab = ref<'profiles' | 'relations'>('profiles')
const canvas = computed(() => work.midView === 'canvas')
const history = ref<InstanceType<typeof RelationHistory>>()
const scope = ref<Scope>('all')
const chapterId = ref(work.chapter?.id || '')
const chapter = computed(() => work.bundle?.chapters.find((c) => c.id === chapterId.value) || work.chapter)
const cast = computed(() =>
  projectCast(
    work.characters,
    work.bundle?.relations || [],
    work.bundle?.appearances || [],
    scope.value,
    chapter.value,
  ),
)
const connections = computed(() =>
  cast.value.relations.filter((r) => r.fromId === editId.value || r.toId === editId.value),
)
function otherName(from: string, to: string) {
  return work.characters.find((p) => p.id === (from === editId.value ? to : from))?.name
}
function view(next: 'profiles' | 'relations') {
  work.midView = 'cast'
  tab.value = next
}
function showRelations(person: string, rel = '') {
  view('relations')
  history.value?.focus(person, rel)
}
function changeRange(id: string) {
  if (!id) scope.value = 'all'
  if (id) chapterId.value = id
}
const byCharacter = computed(() => {
  const index = new Map<string, typeof cast.value.apps>()
  for (const app of [...cast.value.apps].sort((a,b) => a.idx-b.idx)) {
    const group = index.get(app.characterId) || []
    group.push(app)
    index.set(app.characterId, group)
  }
  return index
})
function appearances(id: string) {
  return byCharacter.value.get(id) || []
}
const filter = ref<'all' | 'pinned' | 'pending' | 'appeared' | 'never'>('all')
const newName = ref('')
const newRole = ref('')
const newBio = ref('')
const editId = ref('')
defineExpose({ selectedCharacter: () => editId.value })
const editName = ref('')
const editRole = ref('')
const editBio = ref('')
const freezeName = ref(false)
const freezeRole = ref(false)
const freezeBio = ref(false)
const freezeFacts = ref('')
const editErr = ref('')
const charLedger = ref<
  { label: string; value: string; fromChapter: number; source: string; chapterId: string }[]
>([])

function frozenItems(raw?: string) {
  try {
    return (JSON.parse(raw || '[]') as string[]) || []
  } catch {
    return [] as string[]
  }
}

function isPinned(ch: Character) {
  return frozenItems(ch.frozenJson).length > 0
}

const list = computed(() => {
  const all = cast.value.people
  return all.filter((ch) => {
    const apps = appearances(ch.id)
    if (filter.value === 'pinned') return isPinned(ch)
    if (filter.value === 'pending') return ch.status === 'pending' || ch.needsReview
    if (filter.value === 'appeared') return apps.length > 0
    if (filter.value === 'never') return apps.length === 0
    return true
  })
})

async function addCharacter() {
  if (!work.bundle || !newName.value.trim()) return
  const ch = await api.post<Character>(`/api/v1/works/${work.bundle.id}/characters`, {
    name: newName.value.trim(),
    role: newRole.value.trim(),
    bio: newBio.value.trim(),
  })
  work.replaceChar(ch)
  scope.value = 'all'
  filter.value = 'all'
  newName.value = ''
  newRole.value = ''
  newBio.value = ''
  openEdit(ch)
}

function openEdit(ch: Character) {
  work.setFocusCast(ch.id)
  editId.value = ch.id
  editName.value = ch.name
  editRole.value = ch.role
  editBio.value = ch.bio
  const items = frozenItems(ch.frozenJson)
  freezeName.value = items.includes('name')
  freezeRole.value = items.includes('role')
  freezeBio.value = items.includes('bio')
  freezeFacts.value = items.filter((x) => x !== 'name' && x !== 'role' && x !== 'bio').join('\n')
  editErr.value = ''
  void loadCharLedger(ch.id)
}

function encodeFrozen() {
  const items: string[] = []
  if (freezeName.value) items.push('name')
  if (freezeRole.value) items.push('role')
  if (freezeBio.value) items.push('bio')
  for (const line of freezeFacts.value.split('\n')) {
    const t = line.trim()
    if (t) items.push(t)
  }
  return JSON.stringify(items)
}

async function saveEdit() {
  if (!editId.value) return
  editErr.value = ''
  try {
    const ch = await api.put<Character>(`/api/v1/characters/${editId.value}`, {
      name: editName.value,
      role: editRole.value,
      bio: editBio.value,
      frozenJson: encodeFrozen(),
    })
    work.replaceChar(ch)
  } catch (e: any) {
    editErr.value = e.message || String(e)
  }
}

let request = 0
async function loadCharLedger(characterId: string) {
  if (!work.bundle) return
  const seq = ++request
  charLedger.value = []
  const until = scope.value === 'all' ? 0 : (chapter.value?.idx || 0) + 1
  try {
    const res = await api.get<{ items: typeof charLedger.value }>(
      `/api/v1/characters/${characterId}/ledger?until=${until || 0}`,
    )
    if (seq === request)
      charLedger.value = (res.items || []).filter(
        (row) => scope.value !== 'here' || row.chapterId === chapter.value?.id,
      )
  } catch {
    if (seq === request) charLedger.value = []
  }
}

function citeChar(ch: Character) {
  citations.upsert({ id: `char:${ch.id}`, kind: 'character', label: ch.name })
}

watch(
  () => work.chapter?.id,
  (id) => (chapterId.value = id || ''),
)
watch(() => work.bundle?.relations, () => {
  if (editId.value) void loadCharLedger(editId.value)
}, {deep:true})
watch([scope, chapter], () => {
  if (editId.value) void loadCharLedger(editId.value)
})
function changed() {
  emit('changed')
}
</script>

<template>
  <div class="cast-shell">
    <div class="cast-nav">
      <button :class="{ ghost: canvas || tab !== 'profiles' }" @click="view('profiles')">角色档案</button>
      <button :class="{ ghost: canvas || tab !== 'relations' }" @click="view('relations')">关系演变</button>
      <button :class="{ ghost: !canvas }" @click="work.midView = 'canvas'">手绘画布</button>
      <template v-if="!canvas">
        <select v-model="scope" aria-label="角色和关系范围">
          <option value="all">全书</option>
          <option value="through" :disabled="!chapter">截至本章</option>
          <option value="here" :disabled="!chapter">本章出场</option>
        </select>
        <select v-if="scope !== 'all'" v-model="chapterId" aria-label="浏览角色章节">
          <option v-for="c in work.bundle?.chapters" :key="c.id" :value="c.id">
            第{{ c.idx }}章 {{ c.title }}
          </option>
        </select>
      </template>
      <template v-else>
        <select v-model="work.pageId" aria-label="全书画布">
          <option v-for="p in work.bundle?.pages" :key="p.id" :value="p.id">{{ p.title }}</option>
        </select>
        <button class="ghost" @click="emit('newPage')">＋ 新画布</button>
        <span class="hint">全书最新关系</span>
      </template>
    </div>
    <div v-show="canvas" class="canvas-area"><slot /></div>
    <RelationHistory
      :visible="work.midView === 'cast' && tab === 'relations'"
      v-show="!canvas && tab === 'relations'"
      ref="history"
      :links="cast.relations"
      :people="cast.people"
      :scope="scope"
      :chapter="chapter"
      @range="changeRange"
      @chapter="emit('chapter', $event)"
      @changed="changed"
      @profiles="view('profiles')"
    />
    <div v-show="!canvas && tab === 'profiles'" class="cast-desk">
      <div class="cast-toolbar">
        <div class="cast-filters">
          <button class="ghost" type="button" :class="{ active: filter === 'all' }" @click="filter = 'all'">
            全部
          </button>
          <button
            class="ghost"
            type="button"
            :class="{ active: filter === 'pinned' }"
            @click="filter = 'pinned'"
          >
            钉死
          </button>
          <button
            class="ghost"
            type="button"
            :class="{ active: filter === 'pending' }"
            @click="filter = 'pending'"
          >
            待校对
          </button>
          <button
            class="ghost"
            type="button"
            :class="{ active: filter === 'appeared' }"
            @click="filter = 'appeared'"
          >
            已出场
          </button>
          <button
            class="ghost"
            type="button"
            :class="{ active: filter === 'never' }"
            @click="filter = 'never'"
          >
            未出场
          </button>
        </div>
        <span class="hint">{{ list.length }} / {{ cast.people.length }} 人</span>
      </div>

      <details class="cast-new">
        <summary>＋ 添加角色</summary>
        <div class="form-row">
          <input v-model="newName" placeholder="姓名" @keydown.enter="addCharacter" />
        </div>
        <div class="form-row"><input v-model="newRole" placeholder="身份" /></div>
        <div class="form-row"><input v-model="newBio" placeholder="简介 / 冻结前的人设" /></div>
        <button type="button" @click="addCharacter">添加角色</button>
        <p class="hint">导入角色先去校对台钉死。此处可随时新建并进入设定。</p>
      </details>

      <div class="cast-grid">
        <div class="cast-list">
          <div
            v-for="ch in list"
            :key="ch.id"
            class="char-block"
            :class="{ active: editId === ch.id, lit: work.focusCastId === ch.id }"
          >
            <div class="item" @click="openEdit(ch)">
              <span>
                {{ ch.name }}
                <em v-if="ch.status === 'pending' || ch.needsReview" class="badge">待校对</em>
                <em v-if="isPinned(ch)" class="badge">钉死</em>
              </span>
              <small>{{ ch.role || '无身份' }}</small>
            </div>
            <div class="appear-row">
              <button
                v-for="ap in appearances(ch.id)"
                :key="ap.chapterId"
                class="ghost appear-chip"
                type="button"
                @click="emit('jump', ch, ap.chapterId)"
              >
                第{{ ap.idx }}章 ×{{ ap.count }}
              </button>
              <span v-if="!appearances(ch.id).length" class="hint">无出场</span>
            </div>
            <div class="cast-actions">
              <a href="#" @click.prevent="showRelations(ch.id)">看关系</a>
              <a href="#" @click.prevent="emit('drop', ch.id)">上画布</a>
              <a href="#" @click.prevent="citeChar(ch)">引用</a>
              <a
                v-if="appearances(ch.id).length"
                href="#"
                @click.prevent="emit('jump', ch, appearances(ch.id)[0]?.chapterId)"
                >{{ scope === 'here' ? '跳本章' : '跳首次' }}</a
              >
            </div>
          </div>
          <p v-if="!list.length" class="hint" style="padding: 12px">
            此范围没有匹配角色。可切换到全书，或检查该章出场索引。
          </p>
        </div>

        <div v-if="editId && list.some((c) => c.id === editId)" class="cast-detail edit-box">
          <div class="links">
            <button class="ghost" @click="showRelations(editId)">
              关系演变 · {{ connections.length }} 条 →
            </button>
            <button v-for="r in connections" :key="r.id" class="ghost" @click="showRelations(editId, r.id)">
              {{ r.fromId === editId ? '→' : '←' }} {{ otherName(r.fromId, r.toId) }} · {{ r.kind }}
              <small>{{
                r.history.at(-1)?.fromChapter ? '第' + r.history.at(-1)?.fromChapter + '章起' : '初始'
              }}</small>
            </button>
          </div>
          <strong>全书设定</strong>
          <input v-model="editName" :disabled="freezeName" placeholder="姓名" />
          <input v-model="editRole" :disabled="freezeRole" placeholder="身份" />
          <textarea v-model="editBio" :disabled="freezeBio" placeholder="简介" />
          <label class="hint"><input v-model="freezeName" type="checkbox" /> 钉死姓名</label>
          <label class="hint"><input v-model="freezeRole" type="checkbox" /> 钉死身份</label>
          <label class="hint"><input v-model="freezeBio" type="checkbox" /> 钉死简介</label>
          <textarea v-model="freezeFacts" placeholder="其他冻结事实，一行一条，例如：左手缺指" />
          <button type="button" @click="saveEdit">保存设定</button>
          <p v-if="editErr" class="err">{{ editErr }}</p>
          <div class="ledger-list">
            <div class="hint">
              动态账本 ·
              {{
                scope === 'all' ? '全书' : (scope === 'through' ? '截至' : '仅') + '第' + chapter?.idx + '章'
              }}
            </div>
            <div v-for="row in charLedger" :key="row.label + row.fromChapter + row.value" class="item">
              <span>第{{ row.fromChapter }}章 · {{ row.label }}：{{ row.value }}</span>
              <small>{{ row.source }}</small>
            </div>
            <p v-if="!charLedger.length" class="hint">尚无入账动态；确认章并采用建议后会出现。</p>
          </div>
        </div>
        <div v-else class="cast-detail hint" style="padding: 16px">
          点左侧角色查看设定与账本，也可进入关系演变按人查看。
        </div>
      </div>
    </div>
  </div>
</template>
<style scoped>
.cast-shell {
  display: flex;
  flex-direction: column;
  min-height: 0;
  background: var(--panel);
  container-type: inline-size;
}
.cast-nav,
.links {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.cast-nav {
  padding: 10px 14px;
  border-bottom: 1px solid var(--line);
}
.cast-nav select {
  padding: 6px;
  max-width: 190px;
  min-width: 0;
}
.cast-nav select:first-of-type {
  margin-left: auto;
}
.cast-nav button,
.links button {
  font-size: 13px;
  padding: 6px 10px;
}
.cast-desk,
.canvas-area {
  flex: 1;
  min-height: 0;
}
.cast-new summary {
  cursor: pointer;
  color: var(--seal);
}
.cast-toolbar {
  flex-wrap: wrap;
}
.links {
  margin-bottom: 10px;
}
.links small {
  color: var(--muted);
}
@container (max-width:570px) {
  .cast-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .cast-detail {
    position: static;
  }
  .cast-list {
    max-height: 270px;
  }
}
</style>
