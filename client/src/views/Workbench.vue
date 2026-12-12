<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, type Character, type Chapter, type ChapterVersion, type DiffSpan, type ImportJob, type Page } from '../api'
import AgentPane from '../components/agent/AgentPane.vue'
import RelationCanvas from '../components/canvas/RelationCanvas.vue'
import ChapterBody from '../components/editor/ChapterBody.vue'
import Timeline from '../components/timeline/Timeline.vue'
import { rememberWork } from '../lastWork'
import { acquireLease, startLeaseHeartbeat, stopLeaseHeartbeat } from '../session'
import { useWorkStore } from '../stores/work'

const props = defineProps<{ workId?: string }>()
const route = useRoute()
const router = useRouter()
const work = useWorkStore()
const canvas = ref<{ addCharacter: (id: string) => void } | null>(null)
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
const err = ref('')
const importText = ref('')
const copyrightAck = ref(false)
const importing = ref(false)
const importMsg = ref('')
const impact = ref('')
const showDiff = ref(false)
const spans = ref<DiffSpan[]>([])
const versions = ref<ChapterVersion[]>([])
const restoreId = ref('')

const workId = () => props.workId || String(route.params.workId)
const locked = computed(() => work.chapter?.status === 'confirmed')

onMounted(async () => {
  try {
    rememberWork(workId())
    await acquireLease(workId(), true)
    startLeaseHeartbeat(workId())
    await work.load(workId())
    await loadVersions()
    const q = String(route.query.chapter || '')
    const nm = String(route.query.name || '')
    if (q && work.bundle?.chapters.some((c) => c.id === q)) {
      const ch = work.characters.find((x) => x.name === nm)
      work.jumpTo(q, ch ? labelsOf(ch) : nm ? [nm] : [])
    }
  } catch (e: any) {
    err.value = e.message || String(e)
  }
})

onUnmounted(stopLeaseHeartbeat)

watch(() => work.chapterId, loadVersions)

async function addCharacter() {
  if (!work.bundle || !newName.value.trim()) return
  const ch = await api.post<Character>(`/api/v1/works/${work.bundle.id}/characters`, {
    name: newName.value.trim(),
    role: newRole.value.trim(),
    bio: newBio.value.trim(),
  })
  work.replaceChar(ch)
  canvas.value?.addCharacter(ch.id)
  newName.value = ''
  newRole.value = ''
  newBio.value = ''
}

function dropToCanvas(id: string) {
  canvas.value?.addCharacter(id)
}

function labelsOf(ch?: Character | null) {
  if (!ch) return [] as string[]
  let extra: string[] = []
  try {
    extra = JSON.parse(ch.aliasesJson || '[]')
  } catch {
    extra = []
  }
  return [ch.name, ...extra].filter(Boolean)
}

function jumpChar(ch: Character, chapterId?: string) {
  const apps = work.appearancesOf(ch.id)
  const target = chapterId || apps[0]?.chapterId
  if (!target) return
  showDiff.value = false
  work.jumpTo(target, labelsOf(ch))
}

function frozenItems(raw?: string) {
  try {
    return (JSON.parse(raw || '[]') as string[]) || []
  } catch {
    return [] as string[]
  }
}

function openEdit(ch: Character) {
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

function selectChapter(id: string) {
  work.chapterId = id
  work.highlightLabels = []
  showDiff.value = false
  impact.value = ''
  work.midView = 'write'
}

function showCanvas() {
  work.midView = 'canvas'
}

function showWrite() {
  work.midView = 'write'
}

function showTimeline() {
  work.midView = 'timeline'
}

async function addPage() {
  if (!work.bundle) return
  const n = work.bundle.pages.length + 1
  const p = await api.post<Page>(`/api/v1/works/${work.bundle.id}/pages`, { title: '关系 ' + n, kind: 'relation' })
  work.replacePage(p)
  work.pageId = p.id
  work.midView = 'canvas'
}

async function addChapter() {
  if (!work.bundle) return
  const ch = await api.post<Chapter>(`/api/v1/works/${work.bundle.id}/chapters`, {})
  work.replaceChapter(ch)
  work.chapterId = ch.id
  work.midView = 'write'
}

async function pumpImport(body: { text?: string; copyrightAck?: boolean; jobId?: string }) {
  if (!work.bundle) return
  let job = await api.post<ImportJob>(`/api/v1/works/${work.bundle.id}/import`, body)
  importMsg.value = job.note || `切章 ${job.doneParts}/${job.totalParts}`
  while (job.status !== 'done' && job.status !== 'failed') {
    job = await api.post<ImportJob>(`/api/v1/works/${work.bundle.id}/import`, { jobId: job.id })
    importMsg.value = job.note || `切章 ${job.doneParts}/${job.totalParts}`
  }
  await work.load(work.bundle.id)
  if (job.status === 'failed') {
    importMsg.value = job.error || job.note || httperrResume()
    return
  }
  importText.value = ''
  if (job.nameCount > 0) {
    await router.push(`/w/${work.bundle.id}/review`)
  }
}

function httperrResume() {
  return '导入可从中断处继续'
}

async function runImport() {
  if (!work.bundle) return
  importing.value = true
  importMsg.value = ''
  try {
    await pumpImport({ text: importText.value, copyrightAck: copyrightAck.value })
  } catch (e: any) {
    importMsg.value = e.message || String(e)
  } finally {
    importing.value = false
  }
}

async function continueImport() {
  const job = work.bundle?.importJob
  if (!job?.id) return
  importing.value = true
  try {
    await pumpImport({ jobId: job.id })
  } catch (e: any) {
    importMsg.value = e.message || String(e)
  } finally {
    importing.value = false
  }
}

async function pickFile(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  if (!file) return
  importText.value = await file.text()
}

async function confirmChapter() {
  if (!work.chapter) return
  const res = await api.post<{
    chapter: Chapter
    impact: { laterConfirmed: number; note: string; events?: number; ledger?: number; proposals?: number; places?: number; threads?: number }
  }>(`/api/v1/chapters/${work.chapter.id}/confirm`)
  work.replaceChapter(res.chapter)
  const bits = [res.impact.note]
  if (res.impact.ledger) bits.push(`入账 ${res.impact.ledger} 条出场。`)
  if (res.impact.proposals) bits.push(`建议 ${res.impact.proposals} 条。`)
  if (res.impact.places) bits.push(`地点 ${res.impact.places} 处。`)
  if (res.impact.threads) bits.push(`线索建议 ${res.impact.threads} 条。`)
  if (res.impact.laterConfirmed) bits.push(`后续已确认 ${res.impact.laterConfirmed} 章。`)
  impact.value = bits.join(' ')
  await work.load(workId())
  await loadVersions()
  work.midView = 'timeline'
}

async function reopenChapter() {
  if (!work.chapter) return
  const res = await api.post<{ chapter: Chapter; impact: { laterConfirmed: number; note: string } }>(
    `/api/v1/chapters/${work.chapter.id}/reopen`,
  )
  work.replaceChapter(res.chapter)
  impact.value = res.impact.note + (res.impact.laterConfirmed ? ` 后续已确认 ${res.impact.laterConfirmed} 章。` : '')
}

async function toggleDiff() {
  if (!work.chapter) return
  showDiff.value = !showDiff.value
  if (showDiff.value) {
    const res = await api.get<{ spans: DiffSpan[] }>(`/api/v1/chapters/${work.chapter.id}/diff`)
    spans.value = res.spans || []
  }
}

async function loadVersions() {
  if (!work.chapter) return
  const res = await api.get<{ items: ChapterVersion[] }>(`/api/v1/chapters/${work.chapter.id}/versions`)
  versions.value = res.items || []
  restoreId.value = versions.value[0]?.id || ''
}

async function restoreVersion() {
  if (!work.chapter || !restoreId.value) return
  const ch = await api.post<Chapter>(`/api/v1/chapters/${work.chapter.id}/restore`, { versionId: restoreId.value })
  work.replaceChapter(ch)
  impact.value = '已回滚到所选版本。确认稿须先重开修改。'
  await loadVersions()
}

</script>

<template>
  <div v-if="err" class="library">{{ err }}</div>
  <div v-else-if="work.bundle" class="workbench">
    <aside class="pane">
      <div class="pane-h">作品</div>
      <div class="side-section">
        <RouterLink to="/">← 书库</RouterLink>
        <h3 style="margin: 8px 0 4px">{{ work.bundle.title }}</h3>
        <p class="hint">{{ work.bundle.genre }} · {{ work.bundle.wordCount }} 字</p>
        <RouterLink :to="`/w/${work.bundle.id}/review`">
          校对台<template v-if="work.bundle.reviewPending">（{{ work.bundle.reviewPending }} 个待处理）</template>
        </RouterLink>
      </div>
      <div class="pane-h">画布页</div>
      <div class="side-section">
        <div
          v-for="p in work.bundle.pages"
          :key="p.id"
          class="item"
          :class="{ active: p.id === work.pageId }"
          @click="work.pageId = p.id; work.midView = 'canvas'"
        >
          <span>{{ p.title }}</span>
          <small>关系</small>
        </div>
        <button class="ghost" type="button" style="margin-top: 8px" @click="addPage">+ 新关系页</button>
      </div>
      <div class="pane-h">导入</div>
      <div class="side-section">
        <textarea v-model="importText" class="import-box" placeholder="粘贴纯文本 / Markdown。识别「第X章」标题；没有标题则按长度切章。" />
        <input type="file" accept=".txt,.md,text/plain" @change="pickFile" />
        <label class="hint" style="display: flex; gap: 6px; align-items: flex-start; margin-top: 8px">
          <input v-model="copyrightAck" type="checkbox" />
          我确认导入内容的版权由自己负责，仅供个人拆解学习或改编。
        </label>
        <button type="button" style="margin-top: 8px" :disabled="importing" @click="runImport">切章导入</button>
        <button
          v-if="work.bundle.importJob && work.bundle.importJob.status !== 'done'"
          class="ghost"
          type="button"
          style="margin-top: 8px; margin-left: 8px"
          :disabled="importing"
          @click="continueImport"
        >
          继续导入（{{ work.bundle.importJob.doneParts }}/{{ work.bundle.importJob.totalParts }}）
        </button>
        <p v-if="importMsg" class="hint" style="margin-top: 8px">{{ importMsg }}</p>
      </div>
      <div class="pane-h">章</div>
      <div class="side-section">
        <div
          v-for="c in work.bundle.chapters"
          :key="c.id"
          class="item"
          :class="{ active: c.id === work.chapterId }"
          @click="selectChapter(c.id)"
        >
          <span>{{ c.title }}</span>
          <small>
            {{ c.status === 'confirmed' ? '确认' : '草稿' }}
            <template v-if="c.needsSplit"> · 待切</template>
          </small>
        </div>
        <button class="ghost" type="button" style="margin-top: 8px" @click="addChapter">+ 新章</button>
      </div>
      <div v-if="work.bundle.locations?.length" class="pane-h">地点</div>
      <div v-if="work.bundle.locations?.length" class="side-section">
        <div v-for="p in work.bundle.locations" :key="p.id" class="item" @click="showTimeline">
          <span>{{ p.name }}</span>
        </div>
      </div>
      <div class="pane-h">角色</div>
      <div class="side-section">
        <div
          v-for="ch in work.characters.filter((x) => x.status !== 'ignored')"
          :key="ch.id"
          class="char-block"
        >
          <div class="item" @click="dropToCanvas(ch.id)">
            <span>
              {{ ch.name }}
              <em v-if="ch.status === 'pending' || ch.needsReview" class="badge">待校对</em>
              <em v-if="frozenItems(ch.frozenJson).length" class="badge">钉死</em>
            </span>
            <small @click.stop="openEdit(ch)">设定</small>
          </div>
          <div class="appear-row">
            <button
              v-for="ap in work.appearancesOf(ch.id)"
              :key="ap.chapterId"
              class="ghost appear-chip"
              type="button"
              @click="jumpChar(ch, ap.chapterId)"
            >
              第{{ ap.idx }}章 ×{{ ap.count }}
            </button>
            <span v-if="!work.appearancesOf(ch.id).length" class="hint">无出场</span>
          </div>
        </div>
        <div v-if="editId" class="edit-box">
          <input v-model="editName" :disabled="freezeName" placeholder="姓名" />
          <input v-model="editRole" :disabled="freezeRole" placeholder="身份" />
          <textarea v-model="editBio" :disabled="freezeBio" placeholder="简介" />
          <label class="hint"><input v-model="freezeName" type="checkbox" /> 钉死姓名</label>
          <label class="hint"><input v-model="freezeRole" type="checkbox" /> 钉死身份</label>
          <label class="hint"><input v-model="freezeBio" type="checkbox" /> 钉死简介</label>
          <textarea v-model="freezeFacts" placeholder="其他冻结事实，一行一条，例如：左手缺指" />
          <button type="button" @click="saveEdit">保存设定</button>
          <p v-if="editErr" class="err">{{ editErr }}</p>
        </div>
        <div class="form-row"><input v-model="newName" placeholder="姓名" /></div>
        <div class="form-row"><input v-model="newRole" placeholder="身份" /></div>
        <div class="form-row"><input v-model="newBio" placeholder="简介 / 冻结前的人设" /></div>
        <button type="button" style="margin-top: 8px" @click="addCharacter">添加角色</button>
        <p class="hint" style="margin-top: 10px">导入角色先去校对台钉死。此处可冻结姓名/身份/简介，生成必须遵守。</p>
      </div>
    </aside>

    <main class="mid">
      <div class="mid-bar">
        <button class="tab" :class="{ active: work.midView === 'canvas' }" type="button" @click="showCanvas">关系</button>
        <button class="tab" :class="{ active: work.midView === 'write' }" type="button" @click="showWrite">正文</button>
        <button class="tab" :class="{ active: work.midView === 'timeline' }" type="button" @click="showTimeline">时间线</button>
        <span class="hint" v-if="work.midView === 'canvas'">空格/中键平移 · 左键拖出选框 · 滚轮缩放</span>
        <span class="hint" v-else-if="work.midView === 'timeline'">人 / 章出场矩阵 · 点格子跳正文</span>
        <span class="hint" v-else>{{ work.chapter?.title || '正文' }}{{ locked ? ' · 确认稿只读' : ' · 手改留在本章' }}</span>
        <span style="flex: 1" />
        <template v-if="work.midView === 'write'">
          <span v-if="locked" class="badge">已确认</span>
          <button v-if="!locked" class="ghost" type="button" @click="confirmChapter">本章确认</button>
          <button v-else class="ghost" type="button" @click="reopenChapter">重开修改</button>
          <button class="ghost" type="button" @click="toggleDiff">{{ showDiff ? '关对比' : '版本对比' }}</button>
          <select v-if="versions.length && !locked" v-model="restoreId" style="max-width: 200px">
            <option v-for="v in versions" :key="v.id" :value="v.id">{{ v.source }} · {{ (v.createdAt || '').slice(0, 16) }}</option>
          </select>
          <button v-if="versions.length && !locked" class="ghost" type="button" @click="restoreVersion">回滚此版本</button>
        </template>
      </div>
      <div v-show="work.midView === 'canvas'" class="canvas-slot">
        <RelationCanvas
          :key="work.page?.id || 'page'"
          ref="canvas"
          @jump="(id) => { const ch = work.characters.find((x) => x.id === id); if (ch) jumpChar(ch) }"
        />
      </div>
      <Timeline
        v-show="work.midView === 'timeline'"
        @jump="(cid, chapterId) => { const ch = work.characters.find((x) => x.id === cid); if (ch) jumpChar(ch, chapterId) }"
      />
      <section v-show="work.midView === 'write'" class="editor">
        <p v-if="impact" class="hint" style="padding: 0 18px">{{ impact }}</p>
        <div v-if="showDiff" class="diff">
          <div v-for="(s, i) in spans" :key="i" :class="'diff-' + s.kind">{{ s.text || ' ' }}</div>
          <p v-if="!spans.length" class="hint">还没有可对比的确认版本。</p>
        </div>
        <ChapterBody
          v-else-if="work.chapter"
          :key="work.chapter.id"
          :body="work.chapter.body"
          :locked="locked"
          :labels="work.highlightLabels"
          @update:body="work.chapter && (work.chapter.body = $event)"
        />
        <p v-if="work.highlightLabels.length" class="hint" style="padding: 6px 18px">
          已跳到「{{ work.highlightLabels[0] }}」首次出场。点章列表可退出高亮并编辑。
        </p>
      </section>
    </main>

    <AgentPane />
  </div>
  <div v-else class="library hint">载入作品…</div>
</template>
