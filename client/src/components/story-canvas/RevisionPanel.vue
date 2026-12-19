<script setup lang="ts">
import { computed, ref, watch, onMounted } from 'vue'
import { api, type WorkBundle } from '../../api'
import { useWorkStore } from '../../stores/work'
import { useAgentStore } from '../../stores/agent'
import {
  names,
  missingDependencies,
  availableImpacts,
  type Impact,
  type Revision,
  type ReviewState,
  type Pending,
  type Receipt,
} from './revision'
const props = defineProps<{
  chapter: string
  scene: string
  through: string
  dirty: boolean
  seed?: string
}>()
const emit = defineEmits<{ close: []; go: [i: Impact]; refresh: [] }>()
const work = useWorkStore(),
  agent = useAgentStore(),
  workId = work.bundle!.id
const root = '/api/v1/works/' + workId,
  base = root + '/story-canvas'
const query = new URLSearchParams({
  chapterId: props.chapter,
  sceneId: props.scene,
  throughChapterId: props.through,
})
const key = 'scene-commit:' + workId + ':' + props.scene
const state = ref<ReviewState>(),
  preview = ref<Revision>(),
  recovered = ref<Revision>()
const summary = ref(''),
  constraints = ref(''),
  forbidden = ref(''),
  relationId = ref(''),
  relationValue = ref('')
const manual = ref(''),
  editing = ref(false),
  selected = ref<string[]>([]),
  keep = ref<string[]>([])
const busy = ref(''),
  error = ref(''),
  notice = ref(''),
  pending = ref<Pending>(),
  undoCheck = ref(false)
const ctx = computed(() => state.value?.context)
const display = computed(() => preview.value || ctx.value)
const body = computed(() => preview.value?.items.find((i) => i.id === 'body'))
const missing = computed(() => (preview.value ? missingDependencies(preview.value, selected.value) : []))
const impacts = computed(() => (display.value ? availableImpacts(display.value, selected.value) : []))
const stale = computed(
  () =>
    preview.value &&
    (preview.value.stale ||
      preview.value.input.revision !== ctx.value?.input.revision ||
      Date.parse(preview.value.expiresAt) <= Date.now()),
)
const changed = computed(() => {
  const v = preview.value
  if (!v) return false
  const i = v.input
  return (
    i.summary !== summary.value ||
    i.constraints !== constraints.value ||
    i.forbidden !== forbidden.value ||
    i.relationId !== relationId.value ||
    i.relationValue !== relationValue.value ||
    (editing.value && manual.value !== body.value?.after)
  )
})
const blocked = computed(() => !!busy.value || !!pending.value || props.dirty || !!ctx.value?.locked)
watch(
  selected,
  () => {
    keep.value = keep.value.filter((k) => impacts.value.some((i) => i.key === k))
  },
  { deep: true },
)
function usePreview(v: Revision) {
  preview.value = v
  selected.value = v.items.some((i) => i.id === 'outline') ? ['outline'] : []
  keep.value = []
  const i = v.input
  summary.value = i.summary
  constraints.value = i.constraints
  forbidden.value = i.forbidden
  relationId.value = i.relationId
  relationValue.value = i.relationValue
}
function acceptAgent() {
  const v = work.canvasRevision
  if (!v || v.input.sceneId !== props.scene || v.input.throughChapterId !== props.through) return
  if (preview.value || editing.value || summary.value !== ctx.value?.summary) recovered.value = v
  else usePreview(v)
  work.canvasRevision = undefined
}
watch(() => work.canvasRevision, acceptAgent)
async function load(initial = false) {
  const d = await api.get<ReviewState>(base + '/revisions?' + query)
  state.value = d
  if (initial) {
    summary.value = props.seed ?? d.context.summary
    if (work.canvasRevision) acceptAgent()
    else if (d.preview) recovered.value = d.preview
  }
}
onMounted(async () => {
  try {
    const stored = sessionStorage.getItem(key)
    if (stored) pending.value = JSON.parse(stored)
    await load(true)
    if (pending.value) await checkReceipt()
  } catch (e: any) {
    error.value = e.message
  }
})
function edit() {
  manual.value = body.value?.after ?? ctx.value?.original ?? ''
  editing.value = true
}
async function prepare(action: 'inspect' | 'generate' | 'manual' | 'outline') {
  if (blocked.value || !ctx.value) return
  busy.value = action
  error.value = ''
  notice.value = ''
  const generate = action === 'generate'
  try {
    const result = await api.post<Revision>(base + '/changes/preview', {
      kind: 'revise_scene',
      chapterId: props.chapter,
      sceneId: props.scene,
      throughChapterId: props.through,
      revision: ctx.value.input.revision,
      summary: summary.value,
      constraints: constraints.value,
      forbidden: forbidden.value,
      relationId: action === 'outline' ? '' : relationId.value,
      relationValue: action === 'outline' ? '' : relationValue.value,
      generateBody: generate,
      replacement: action === 'manual' ? manual.value : '',
    })
    if (editing.value && generate) {
      recovered.value = result
      notice.value = '已生成另一份候选，手改文本仍保留。'
      return
    }
    usePreview(result)
    if (action === 'outline' && result.items.length === 1 && !result.stale) await submit(false)
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = ''
  }
}
async function discard() {
  if (!preview.value || pending.value) return
  try {
    await api.post(base + '/revisions/' + preview.value.previewId + '/discard', {})
    preview.value = undefined
    selected.value = []
    keep.value = []
    editing.value = false
    manual.value = ''
    summary.value = ctx.value?.summary || ''
    notice.value = '已放弃本批，作品未修改。'
  } catch (e: any) {
    error.value = e.message
  }
}
async function sync(r: Receipt) {
  pending.value = undefined
  sessionStorage.removeItem(key)
  preview.value = undefined
  recovered.value = undefined
  editing.value = false
  manual.value = ''
  undoCheck.value = false
  notice.value = r.undoOf ? '已撤销，原变更记录已保留。' : '已保存所选项目。'
  try {
    if (r.bodyChanged) {
      const bundle = await api.get<WorkBundle>(root)
      const updated = bundle.chapters.find((c) => c.id === props.chapter)
      if (!updated || work.bundle?.id !== workId) throw Error()
      if (props.dirty) {
        notice.value = '已保存。本地又有编辑，已保留本地文本，请比较合并。'
      } else work.replaceChapter(updated)
    }
    await load()
    summary.value = ctx.value?.summary || ''
    agent.bumpContent()
    emit('refresh')
  } catch {
    error.value = '已保存，显示待刷新。请重新读取，勿重复提交。'
  }
}
async function checkReceipt() {
  if (!pending.value) return
  try {
    const d = await api.get<{ receipt: Receipt }>(
      base + '/revisions?requestId=' + encodeURIComponent(pending.value.payload.requestId),
    )
    error.value = ''
    await sync(d.receipt)
  } catch (e: any) {
    error.value = e.status === 404 ? '未查到收据，可按原请求重试。' : '结果待核实，请恢复连接后核查收据。'
  }
}
async function send(p: Pending) {
  if (props.dirty || work.bundle?.id !== workId || busy.value === 'save') return
  busy.value = 'save'
  error.value = ''
  try {
    sessionStorage.setItem(key, JSON.stringify(p))
    pending.value = p
    const url = base + '/changes/' + (p.undo ? p.undo + '/undo' : 'commit')
    const r = await api.post<Receipt>(url, p.payload)
    await sync(r)
  } catch (e: any) {
    if (e.status >= 400 && e.status < 500) {
      pending.value = undefined
      sessionStorage.removeItem(key)
      error.value = e.message
      if (e.status === 409 || e.status === 410) {
        if (preview.value) preview.value.stale = true
        try {
          await load()
        } catch {}
      }
    } else await checkReceipt()
  } finally {
    busy.value = ''
  }
}
async function submit(undo: boolean) {
  if (props.dirty || pending.value) return
  const requestId = crypto.randomUUID()
  if (undo && state.value?.undoId) await send({ undo: state.value.undoId, payload: { requestId } })
  else if (
    !undo &&
    preview.value &&
    !missing.value.length &&
    !changed.value &&
    !stale.value &&
    (selected.value.length || keep.value.length)
  )
    await send({
      undo: '',
      payload: {
        requestId,
        previewId: preview.value.previewId,
        selectedItemIds: [...selected.value],
        keepDifferences: [...keep.value],
      },
    })
}
function compareRecovered() {
  if (!recovered.value) return
  const old = preview.value
  usePreview(recovered.value)
  recovered.value = old
}
</script>
<template>
  <div class="shade" @keydown.esc.stop="!busy && emit('close')">
    <section role="dialog" aria-modal="true" aria-label="提纲控文" class="revision">
      <header>
        <strong>提纲控文</strong><span>{{ ctx?.name }}</span
        ><button :disabled="!!busy" @click="emit('close')">关闭</button>
      </header>
      <div class="notices">
        <p v-if="work.chapter?.id !== chapter">
          当前写作章为第 {{ work.chapter?.idx }} 章，本次目标是 {{ ctx?.name }}。
        </p>
        <p v-if="dirty">目标章有未保存文本，请先处理本地编辑。</p>
        <p v-if="ctx?.locked">场景已锁定，仅可查看。</p>
        <p v-if="error" role="alert">{{ error }}</p>
        <p v-if="notice" role="status">{{ notice }}</p>
        <p v-if="pending">
          上次提交结果待核实 <button @click="checkReceipt" :disabled="!!busy">核查收据</button
          ><button :disabled="!!busy || dirty" @click="send(pending)">按原请求重试</button>
        </p>
        <p v-if="recovered">
          <button @click="compareRecovered" :disabled="!!busy">比较另一份候选</button> {{ recovered.name }} ·
          手改文本会保留
        </p>
      </div>
      <div v-if="ctx" class="workspace">
        <div class="controls">
          <h3>一句提纲</h3>
          <small>已保存 · {{ ctx.summary || '未填写' }}</small>
          <textarea
            v-model="summary"
            rows="4"
            aria-label="目标提纲"
            :disabled="blocked"
            placeholder="谁做了什么，导致什么结果？"
          />
          <button @click="summary = ctx.summary" :disabled="blocked">恢复原提纲</button>
          <button
            @click="prepare('outline')"
            :disabled="blocked || !summary.trim() || summary === ctx.summary"
          >
            仅保存提纲
          </button>
          <h3>场前事实与约束</h3>
          <p v-for="(f, i) in ctx.facts" :key="i">{{ f }}</p>
          <small v-if="!ctx.facts.length">当前没有可核实的场前状态。</small>
          <textarea rows="2" placeholder="补充约束或纠正依据" v-model="constraints" :disabled="blocked" />
          <textarea
            rows="2"
            placeholder="禁写项，例如不能提前揭露身份"
            v-model="forbidden"
            :disabled="blocked"
          />
          <template v-if="ctx.impacts.some((i) => i.key.startsWith('relation:'))">
            <label
              >可选场末关系<select v-model="relationId" :disabled="blocked">
                <option value="">不生成关系候选</option>
                <option
                  v-for="i in ctx.impacts.filter((i) => i.key.startsWith('relation:'))"
                  :key="i.key"
                  :value="i.key.slice(9)"
                >
                  {{ i.label }}
                </option>
              </select></label
            >
            <input v-if="relationId" v-model="relationValue" placeholder="本场末新状态" :disabled="blocked" />
          </template>
          <button class="primary wide" :disabled="blocked" @click="prepare('inspect')">预览相关改动</button>
          <h3>影响与依据</h3>
          <template v-for="possible in [false, true]" :key="String(possible)">
            <strong class="group">{{ possible ? '可能冲突' : '确定关联' }}</strong>
            <small v-if="!impacts.some((i) => !!i.possible === possible)">当前没有未处理项</small>
            <article v-for="i in impacts.filter((i) => !!i.possible === possible)" :key="i.key">
              <b>{{ i.label }}</b>
              <p>{{ i.reason }}</p>
              <button v-if="i.eventId || i.sceneId" :disabled="!!busy" @click="emit('go', i)">
                查看来源
              </button>
              <label v-if="preview"
                ><input type="checkbox" v-model="keep" :value="i.key" :disabled="blocked" />保留差异</label
              >
            </article>
          </template>
        </div>
        <div class="compare">
          <h3>
            本场原文 <small>码点 {{ ctx.start }}–{{ ctx.end }} · 不含终点</small>
          </h3>
          <p v-if="ctx.block" class="warn">{{ ctx.block }}</p>
          <pre v-if="ctx.original">{{ ctx.original }}</pre>
          <template v-if="!ctx.block">
            <button class="primary" :disabled="blocked" @click="prepare('generate')">
              {{ busy === 'generate' ? '正在生成…' : '为本场生成改稿' }}
            </button>
            <button :disabled="blocked || editing" @click="edit">手动修订</button>
            <div v-if="editing">
              <textarea rows="8" aria-label="手动修订正文" v-model="manual" :disabled="blocked" />
              <button
                :disabled="blocked || !manual.trim() || manual === ctx.original"
                @click="prepare('manual')"
              >
                重新预览手改
              </button>
              <button :disabled="blocked" @click="editing = false">退出手改</button>
            </div>
          </template>
          <template v-if="preview">
            <h3>逐项比较 · 仅勾选项会写入</h3>
            <p v-if="stale || changed" class="warn">
              {{ stale ? '候选已过期或依据已变化' : '输入已修改' }}，请重新预览。
            </p>
            <article v-for="i in preview.items" :key="i.id">
              <label
                ><input
                  type="checkbox"
                  :value="i.id"
                  v-model="selected"
                  :disabled="blocked || !!stale"
                /><b>{{ names[i.id] }}</b></label
              >
              <small v-if="i.requires.length"> 依赖新提纲</small>
              <p>{{ i.reason }}</p>
              <template v-if="i.id === 'body'">
                <pre
                  class="diff"
                ><span v-for="(d,j) in preview.diff" :key="j" :class="d.kind">{{d.kind==='add'?'＋ ':d.kind==='del'?'− ':'  '}}{{d.text}}</span></pre>
                <details>
                  <summary>完整替代文本</summary>
                  <pre>{{ i.after }}</pre>
                </details>
              </template>
              <p v-else>{{ i.before || '未设置' }} → {{ i.after }}</p>
            </article>
            <p v-if="!preview.items.length">尚无内容变更，可在影响清单标记保留差异。</p>
            <p class="warn" v-if="missing.length">请同时勾选新提纲，或按已保存的提纲重新生成。</p>
          </template>
          <h3 v-if="state?.reviews.length">复核记录</h3>
          <p v-for="r in state?.reviews" :key="r.target">
            {{ r.decision === 'kept' ? '已保留差异' : '待复核' }} · {{ r.reason }}
          </p>
          <p v-if="state?.conflict" class="warn">上次采纳后依据已变化，无法自动撤销。已保留后写内容。</p>
          <details v-if="state?.conflict && (state.previousSummary || state.previousText)">
            <summary>比较上次采纳与当前版本</summary>
            <p v-if="state.previousSummary">采纳提纲 · {{ state.previousSummary }}</p>
            <p v-if="state.previousSummary">当前提纲 · {{ ctx.summary }}</p>
            <template v-if="state.previousText">
              <small>上次采纳的本场正文</small>
              <pre>{{ state.previousText }}</pre>
              <small>{{ ctx.original ? '当前绑定正文' : '定位失效，显示当前全章供查找' }}</small>
              <pre>{{ ctx.original || state.currentBody }}</pre>
            </template>
          </details>
          <template v-if="state?.undoId && !state.conflict">
            <button :disabled="blocked" @click="undoCheck = !undoCheck">撤销上次采纳</button>
            <button v-if="undoCheck" :disabled="blocked" @click="submit(true)">确认恢复写前版本</button>
          </template>
        </div>
      </div>
      <footer v-if="preview">
        <span
          >写入 {{ selected.length }} 项 · 保留 {{ keep.length }} 项 ·
          {{ impacts.length - keep.length }} 项待复核</span
        >
        <button :disabled="!!busy || !!pending" @click="discard">放弃整批</button>
        <button
          class="primary"
          :disabled="blocked || !!stale || changed || !!missing.length || (!selected.length && !keep.length)"
          @click="submit(false)"
        >
          确认采纳
        </button>
      </footer>
    </section>
  </div>
</template>
<style scoped>
.shade {
  position: fixed;
  inset: 0;
  z-index: 120;
  display: grid;
  place-items: center;
  background: #251b1666;
  padding: 3vh 2vw;
}
.revision {
  width: min(1100px, 96vw);
  height: 92vh;
  border-radius: 14px;
  background: var(--panel);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: var(--shadow);
  font:
    14px/1.6 'Microsoft YaHei',
    sans-serif;
  color: var(--ink);
}
header,
footer {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--line);
}
header strong {
  font-size: 18px;
  color: var(--seal);
}
header span,
footer span {
  flex: 1;
}
footer {
  border-top: 1px solid var(--line);
}
.workspace {
  display: grid;
  grid-template-columns: 40% 60%;
  min-height: 0;
  flex: 1;
}
.controls,
.compare {
  overflow: auto;
  padding: 16px 22px;
  overflow-wrap: anywhere;
}
.controls {
  border-right: 1px solid var(--line);
}
.group {
  display: block;
  margin-top: 12px;
}
h3 {
  font-size: 15px;
  margin: 16px 0 8px;
}
h3:first-child {
  margin-top: 0;
}
small {
  color: var(--muted);
  font-weight: 400;
}
button,
textarea,
input,
select {
  border: 1px solid var(--line);
  background: var(--panel);
  border-radius: 7px;
  padding: 7px 10px;
  font: inherit;
  color: var(--ink);
  margin: 4px 4px 4px 0;
}
button {
  cursor: pointer;
  font-size: 13px;
}
textarea,
.wide,
input:not([type='checkbox']),
select {
  width: 100%;
  display: block;
  box-sizing: border-box;
}
textarea {
  resize: vertical;
  background: #fffefa;
}
.primary {
  background: var(--seal);
  color: white;
}
button:disabled {
  opacity: 0.5;
}
input {
  accent-color: var(--seal);
}
article {
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
}
p {
  margin: 5px 0;
}
pre {
  font: inherit;
  line-height: 1.9;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  padding: 13px;
  background: #f6f0e7;
  border-radius: 8px;
  max-height: 36vh;
  overflow: auto;
}
.diff span {
  display: block;
}
.add {
  color: #186544;
  background: #e1efe3;
}
.del {
  color: #933921;
  background: #f7e3dd;
}
.notices p {
  margin: 0;
  padding: 6px 18px;
  background: #f3eada;
}
.warn,
[role='alert'] {
  color: var(--seal);
}
@media (max-width: 720px) {
  .workspace {
    display: block;
    overflow: auto;
  }
  .controls,
  .compare {
    overflow: visible;
  }
}
</style>
