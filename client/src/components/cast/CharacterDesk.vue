<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, type Character } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'

const emit = defineEmits<{
  drop: [id: string]
  jump: [ch: Character, chapterId?: string]
}>()

const work = useWorkStore()
const citations = useCitationStore()

const filter = ref<'all' | 'pinned' | 'pending' | 'appeared' | 'never'>('all')
const newName = ref('')
const newRole = ref('')
const newBio = ref('')
const editId = ref('')
const editName = ref('')
const editRole = ref('')
const editBio = ref('')
const freezeName = ref(false)
const freezeRole = ref(false)
const freezeBio = ref(false)
const freezeFacts = ref('')
const editErr = ref('')
const charLedger = ref<{ label: string; value: string; fromChapter: number; source: string; chapterId: string }[]>([])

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
  const all = work.characters.filter((x) => x.status !== 'ignored')
  return all.filter((ch) => {
    const apps = work.appearancesOf(ch.id)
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

async function loadCharLedger(characterId: string) {
  if (!work.bundle) return
  const until = work.chapter?.idx || 0
  try {
    const res = await api.get<{ items: typeof charLedger.value }>(
      `/api/v1/characters/${characterId}/ledger?until=${until || 0}`,
    )
    charLedger.value = res.items || []
  } catch {
    charLedger.value = []
  }
}

function citeChar(ch: Character) {
  citations.upsert({ id: `char:${ch.id}`, kind: 'character', label: ch.name })
}

watch(
  () => work.chapterId,
  () => {
    if (editId.value) void loadCharLedger(editId.value)
  },
)
</script>

<template>
  <div class="cast-desk">
    <div class="cast-toolbar">
      <div class="cast-filters">
        <button class="ghost" type="button" :class="{ active: filter === 'all' }" @click="filter = 'all'">全部</button>
        <button class="ghost" type="button" :class="{ active: filter === 'pinned' }" @click="filter = 'pinned'">钉死</button>
        <button class="ghost" type="button" :class="{ active: filter === 'pending' }" @click="filter = 'pending'">待校对</button>
        <button class="ghost" type="button" :class="{ active: filter === 'appeared' }" @click="filter = 'appeared'">已出场</button>
        <button class="ghost" type="button" :class="{ active: filter === 'never' }" @click="filter = 'never'">未出场</button>
      </div>
      <span class="hint">{{ list.length }} / {{ work.characters.filter((x) => x.status !== 'ignored').length }} 人</span>
    </div>

    <div class="cast-new">
      <div class="form-row"><input v-model="newName" placeholder="姓名" @keydown.enter="addCharacter" /></div>
      <div class="form-row"><input v-model="newRole" placeholder="身份" /></div>
      <div class="form-row"><input v-model="newBio" placeholder="简介 / 冻结前的人设" /></div>
      <button type="button" @click="addCharacter">添加角色</button>
      <p class="hint">导入角色先去校对台钉死。此处可随时新建并进入设定。</p>
    </div>

    <div class="cast-grid">
      <div class="cast-list">
        <div v-for="ch in list" :key="ch.id" class="char-block" :class="{ active: editId === ch.id, lit: work.focusCastId === ch.id }">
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
              v-for="ap in work.appearancesOf(ch.id)"
              :key="ap.chapterId"
              class="ghost appear-chip"
              type="button"
              @click="emit('jump', ch, ap.chapterId)"
            >
              第{{ ap.idx }}章 ×{{ ap.count }}
            </button>
            <span v-if="!work.appearancesOf(ch.id).length" class="hint">无出场</span>
          </div>
          <div class="cast-actions">
            <a href="#" @click.prevent="emit('drop', ch.id)">上画布</a>
            <a href="#" @click.prevent="citeChar(ch)">引用</a>
            <a
              v-if="work.appearancesOf(ch.id).length"
              href="#"
              @click.prevent="emit('jump', ch)"
            >跳首次</a>
          </div>
        </div>
        <p v-if="!list.length" class="hint" style="padding: 12px">此筛选下没有角色。</p>
      </div>

      <div v-if="editId" class="cast-detail edit-box">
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
          <div class="hint">按章时间线（投影到写作章第{{ work.chapter?.idx || '?' }}章之前）</div>
          <div v-for="row in charLedger" :key="row.label + row.fromChapter + row.value" class="item">
            <span>第{{ row.fromChapter }}章 · {{ row.label }}：{{ row.value }}</span>
            <small>{{ row.source }}</small>
          </div>
          <p v-if="!charLedger.length" class="hint">尚无入账动态；确认章并采用建议后会出现。</p>
        </div>
      </div>
      <div v-else class="cast-detail hint" style="padding: 16px">点左侧角色查看设定与账本，或上方添加新人。</div>
    </div>
  </div>
</template>
