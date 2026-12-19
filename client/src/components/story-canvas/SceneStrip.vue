<script setup lang="ts">
import { ref, computed, watch, nextTick } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'
import type { Graph, Preview } from './relation'
import { roles, moveScene, sceneState, type Page, type Card, type SceneEvent, type Part } from './scenes'
import RevisionPanel from './RevisionPanel.vue'
import type { Impact } from './revision'
import SceneSplit from './SceneSplit.vue'
import CauseLens from './CauseLens.vue'
import RelationPreview from './RelationPreview.vue'
import PlanControls from './PlanControls.vue'
const props = defineProps<{
  chapter: string
  through: string
  initial: string
  event: string
  cause: boolean
  dirty: boolean
  revision: string
}>()
const emit = defineEmits<{
  scene: [id: string]
  version: [id: string]
  read: [e: SceneEvent]
  jump: [id: string, ch: string]
  text: [start: number, quote: string]
  cause: [id: string]
  track: [id: string]
}>()
const work = useWorkStore(),
  base = '/api/v1/works/' + work.bundle!.id + '/story-canvas'
const page = ref<Page>(),
  graph = ref<Graph>(),
  error = ref(''),
  busy = ref(false),
  candidate = ref<Preview>()
const arrange = ref(false),
  selected = ref(props.initial),
  drag = ref(-1),
  tab = ref('events'),
  list = ref<HTMLElement>()
const revising = ref('')
watch(
  () => page.value?.revision,
  (v) => emit('version', v || ''),
)
watch(
  () => work.canvasRevision,
  (v) => {
    if (v && v.input.sceneId === current.value?.id && v.input.chapterId === props.chapter)
      revising.value = v.input.sceneId
  },
)
function goImpact(i: Impact) {
  const s = current.value
  revising.value = ''
  if (i.eventId && events.value.has(i.eventId)) emit('read', events.value.get(i.eventId)!)
  else if (i.key === 'body' && s) {
    if (s.binding === '已绑定' && !props.dirty) locate(s)
    else tab.value = 'quote'
  } else if (i.key.startsWith('relation:')) {
    tab.value = 'turns'
    line.value = i.key.slice(9)
  } else if (i.sceneId) emit('jump', i.sceneId, i.chapterId)
}
const split = ref<{ target?: Card; initial?: Part[] }>()
const rows = computed(() => page.value?.scenes || [])
const current = computed(() => rows.value.find((s) => s.id === selected.value) || rows.value[0])
const events = computed(() => new Map(page.value?.events.map((e) => [e.id, e])))
const target = ref(props.event),
  role = ref('occurrence'),
  label = ref('')
const line = ref(''),
  kind = ref(''),
  note = ref(''),
  source = ref('')
const edge = computed(() => graph.value?.edges.find((e) => e.id === line.value))
const turn = computed(() => edge.value?.stages.find((s) => s.sceneId === current.value?.id && !!s.sceneId))
const actor = (id: string) => graph.value?.tracks.find((t) => t.id === id)?.name
const outOfOrder = computed(() =>
  rows.value
    .filter((s) => s.binding === '已绑定')
    .some((s, i, a) => i > 0 && s.bodyStart < a[i - 1]!.bodyEnd),
)
const related = computed(() => page.value?.links.filter((l) => l.eventId === target.value) || [])
const width = ref(300),
  chart = ref<HTMLElement>()
watch(chart, (el, _, cleanup) => {
  if (!el) return
  const observer = new ResizeObserver(([entry]) => {
    if (entry) width.value = entry.contentRect.width
  })
  observer.observe(el)
  cleanup(() => observer.disconnect())
})
const eventCount = computed(
  () =>
    new Set([
      ...(page.value?.pending || []),
      ...rows.value.flatMap((s) => s.presentations.map((p) => p.eventId).filter(Boolean)),
    ]).size,
)
const trackWidth = computed(() => Math.max(width.value, rows.value.length * 68))
const outline = ref({ title: '', summary: '', tension: 0 })
watch(current, (s) => {
  if (s) outline.value = { title: s.title, summary: s.summary, tension: s.tension }
})
const point = (i: number) => ({
  x: ((i + 0.5) * trackWidth.value) / rows.value.length,
  y: 65 - rows.value[i]!.tension * 10,
})
const request = ref(0)
watch(
  [() => props.chapter, () => props.through, () => props.revision, () => work.bundle, request],
  async (_, __, cleanup) => {
    const ctl = new AbortController()
    cleanup(() => ctl.abort())
    error.value = ''
    page.value = undefined
    candidate.value = undefined
    split.value = undefined
    try {
      const q = new URLSearchParams({ chapterId: props.chapter, throughChapterId: props.through, body: '1' })
      const [d, g] = await Promise.all([
        api.get<Page>(base + '/scenes?' + q, ctl.signal),
        api.get<Graph>(base + '/relations?throughChapterId=' + props.chapter, ctl.signal),
      ])
      if (ctl.signal.aborted) return
      page.value = d
      graph.value = g
      if (!d.scenes.some((s) => s.id === selected.value)) selected.value = d.scenes[0]?.id || ''
      if (!events.value.has(target.value)) target.value = d.pending[0] || ''
      role.value = events.value.get(target.value)?.chapterId === props.chapter ? 'occurrence' : 'flashback'
      if (!g.edges.some((e) => e.id === line.value)) line.value = g.edges[0]?.id || ''
      takeSplit()
    } catch (e: any) {
      if (!ctl.signal.aborted) error.value = e.message
    }
  },
  { immediate: true },
)
function takeSplit() {
  const p = work.canvasSplit
  if (!page.value || !p || p.chapterId !== props.chapter || props.cause) return
  work.canvasSplit = undefined
  if (p.sceneRevision !== page.value.revision) {
    error.value = '拆场依据已变，请重新生成'
    return
  }
  split.value = { initial: p.parts }
}
watch(() => work.canvasSplit, takeSplit)
watch(
  () => props.initial,
  (id) => {
    selected.value = id
  },
)
watch(current, (s) => {
  emit('scene', props.cause ? '' : s?.id || '')
  if (s)
    nextTick(() => list.value?.querySelector('[aria-current=true]')?.scrollIntoView({ block: 'nearest' }))
})
watch([turn, current, edge], () => {
  kind.value = turn.value?.value || ''
  note.value = turn.value?.note || ''
  source.value = turn.value?.evidence?.id || ''
})
watch(target, (id) => {
  role.value = events.value.get(id)?.chapterId === props.chapter ? 'occurrence' : 'flashback'
  label.value = ''
})
function pickPending(id: string) {
  tab.value = 'events'
  target.value = id
}
function choose(id: string) {
  selected.value = id
}
async function preview(data: object) {
  if (!page.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    candidate.value = await api.post<Preview>(base + '/changes/preview', {
      ...data,
      chapterId: props.chapter,
      throughChapterId: props.through,
      revision: page.value.revision,
    })
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function move(i: number, j: number) {
  if (!arrange.value) return
  drag.value = -1
  try {
    const order = moveScene(rows.value, i, j)
    if (order.length) void preview({ op: 'order', order })
  } catch (e: any) {
    error.value = e.message
  }
}
function saveTurn(remove = false) {
  void preview({
    op: remove ? 'remove_turn' : 'turn',
    sceneId: current.value?.id,
    relationId: line.value,
    kind: kind.value,
    note: note.value,
    eventId: source.value,
    id: turn.value?.id,
  })
}
function locate(s: Card) {
  emit(
    'text',
    s.bodyStart,
    Array.from(page.value?.body || '')
      .slice(s.bodyStart, s.bodyEnd)
      .join(''),
  )
}
</script>
<template>
  <section class="strip">
    <header>
      <button :aria-pressed="arrange" @click="arrange = !arrange">{{ arrange ? '完成编排' : '编排' }}</button>
      <template v-if="page && !cause">
        <strong>{{ rows.length }} 场</strong>
        <small
          >{{ eventCount }} 个事件 · {{ page.pending.length }} 待归场 ·
          {{ rows.reduce((n, s) => n + s.presentations.length, 0) }} 次呈现</small
        >
        <button :disabled="!page.body || dirty" @click="split = {}">框选拆场</button>
      </template>
      <small v-if="dirty">有未保存修改，请保存后核实原文。</small>
      <button @click="request++">重新读取</button>
    </header>
    <p role="alert" v-if="error">{{ error }}</p>
    <template v-if="page">
      <CauseLens
        v-if="cause"
        :page="page"
        :base="base"
        :chapter="chapter"
        :through="through"
        :initial="event"
        :arrange="arrange"
        @preview="preview"
        @read="emit('read', $event)"
        @select="emit('track', $event)"
      />
      <template v-else>
        <div ref="chart" class="tension" v-if="rows.length">
          <small>张力 1–5 · 空白为未设，旧值来源未区分</small>
          <svg :width="trackWidth" height="78" role="group" aria-label="场景张力">
            <template v-for="(s, i) in rows" :key="'line' + s.id">
              <line
                v-if="s.tension && rows[i - 1]?.tension"
                :x1="point(i - 1).x"
                :y1="point(i - 1).y"
                :x2="point(i).x"
                :y2="point(i).y"
                stroke="var(--seal)"
                stroke-width="2"
              />
            </template>
            <g
              v-for="(s, i) in rows"
              :key="s.id"
              role="button"
              tabindex="0"
              :aria-label="s.title + ' 张力 ' + (s.tension || '未设')"
              @click="choose(s.id)"
              @keydown.enter="choose(s.id)"
            >
              <rect
                :x="(i * trackWidth) / rows.length"
                :width="trackWidth / rows.length"
                y="0"
                height="78"
                fill="transparent"
              />

              <circle
                v-if="s.tension"
                :cx="point(i).x"
                :cy="point(i).y"
                :r="s.id === current?.id ? 6 : 4"
                fill="var(--seal)"
              />
              <text :x="point(i).x" y="74" text-anchor="middle">场 {{ i + 1 }} · {{ s.tension || '—' }}</text>
            </g>
          </svg>
        </div>
        <div class="columns">
          <div class="cards" ref="list">
            <p v-if="!rows.length">本章还没有场景。框选已保存正文，或让 Agent 按本章内容提议拆场。</p>
            <p class="warn" v-if="outOfOrder">场序与原文字序不同，原文位置已保留。</p>
            <article
              v-for="(s, i) in rows"
              :key="s.id"
              :aria-current="s.id === current?.id"
              @dragover.prevent
              @drop.prevent="move(drag, i)"
              @click="choose(s.id)"
            >
              <button
                class="title"
                @keydown.up.prevent="choose(rows[i - 1]?.id || s.id)"
                @keydown.down.prevent="choose(rows[i + 1]?.id || s.id)"
              >
                {{ i + 1 }} · {{ s.title }}
              </button>
              <small>{{ s.status === 'locked' ? '已锁定 · ' : '' }}{{ s.binding }}</small>
              <p>{{ s.summary || s.beat || '暂无场景提纲' }}</p>
              <small v-for="p in s.presentations" :key="p.id" class="tag"
                >{{ roles[p.role] }} ·
                {{ p.readerLabel || events.get(p.eventId || '')?.title || '不可见' }}</small
              >
              <div v-if="arrange && s.status !== 'locked'">
                <button draggable="true" @dragstart="drag = i" @dragend="drag = -1">⠿ 拖动</button>
                <button :disabled="!i" @click.stop="move(i, i - 1)">上移</button>
                <button :disabled="i === rows.length - 1" @click.stop="move(i, i + 1)">下移</button>
              </div>
            </article>
            <h4>章内待归场</h4>
            <button v-for="id in page.pending" :key="id" @click="pickPending(id)">
              {{ events.get(id)?.source === 'planned' ? '计划 · ' : '' }}{{ events.get(id)?.title }}
            </button>
            <small v-if="!page.pending.length">没有待归场事件</small>
            <PlanControls v-if="arrange && !through" enabled :chapter="chapter" @saved="request++" />
          </div>
          <aside>
            <template v-if="current">
              <strong>{{ current.title }}</strong>
              <button class="primary" @click="revising = current.id">提纲控文</button>
              <p v-if="current.binding === '已失效'" class="warn">
                正文与场景卡可能不同，请核对提纲或重新绑定。
              </p>
              <div class="tabs">
                <button
                  v-for="(v, k) in {
                    events: '事件呈现',
                    turns: '场前 / 场后',
                    quote: '原文',
                    outline: '提纲',
                  }"
                  :key="k"
                  :aria-pressed="tab === k"
                  @click="tab = k"
                >
                  {{ v }}
                </button>
              </div>
              <template v-if="tab === 'events'">
                <div v-for="p in current.presentations" :key="p.id" class="entry">
                  <b>{{ roles[p.role] }} · {{ p.readerLabel || events.get(p.eventId || '')?.title }}</b>
                  <div v-if="p.eventId && events.get(p.eventId)">
                    <button @click="target = p.eventId">查看各次呈现</button
                    ><button @click="emit('read', events.get(p.eventId)!)">回到事件</button>
                  </div>
                  <button v-if="arrange" @click="preview({ op: 'detach', sceneId: current.id, id: p.id })">
                    解除呈现
                  </button>
                </div>
                <label
                  >选择同一事件<select v-model="target">
                    <option value="">选择事件</option>
                    <option v-for="e in page.events" :key="e.id" :value="e.id">
                      第 {{ e.idx }} 章 · {{ e.title }}
                    </option>
                  </select></label
                >
                <template v-if="target">
                  <button @click="emit('cause', target)">追踪因果</button>
                  <p v-if="related.length">已呈现 {{ related.length }} 次</p>
                  <button
                    v-for="l in related"
                    :key="l.sceneId + l.role"
                    @click="emit('jump', l.sceneId, l.chapterId)"
                  >
                    第 {{ l.idx }} 章 · {{ l.title }} · {{ roles[l.role] }}
                  </button>
                  <label
                    >如何呈现<select v-model="role">
                      <option
                        v-for="(v, k) in roles"
                        :key="k"
                        :value="k"
                        :disabled="k === 'occurrence' && events.get(target)?.chapterId !== chapter"
                      >
                        {{ v }}
                      </option>
                    </select></label
                  >
                  <input v-model="label" placeholder="读者此时看到的一句话" />
                  <button
                    class="primary"
                    @click="
                      preview({
                        op: 'present',
                        sceneId: current.id,
                        eventId: target,
                        role,
                        readerLabel: label,
                      })
                    "
                  >
                    预览关联
                  </button>
                </template>
              </template>
              <template v-if="tab === 'turns'">
                <label
                  >有向关系<select v-model="line">
                    <option v-for="e in graph?.edges" :key="e.id" :value="e.id">
                      {{ actor(e.fromId) }} → {{ actor(e.toId) }} · {{ e.value }}
                    </option>
                  </select></label
                >
                <template v-if="edge">
                  <p>
                    场前 {{ sceneState(edge, chapter, current, false) }} → 场后
                    {{ sceneState(edge, chapter, current, true) }}
                  </p>
                  <p>章末 · {{ edge.value }}</p>
                  <p v-if="edge.stages.at(-1)?.review" class="warn">场末与明确章末记录不同，请复核。</p>
                  <input placeholder="场末新状态" v-model="kind" />
                  <textarea rows="2" placeholder="变化缘由" v-model="note" />
                  <select aria-label="转折依据" v-model="source">
                    <option value="">独立记录</option>
                    <option v-for="e in page.events" :key="e.id" :value="e.id">
                      第 {{ e.idx }} 章 · {{ e.title }}
                    </option>
                  </select>
                  <button :disabled="!kind.trim()" class="primary" @click="saveTurn()">
                    {{ turn ? '修正场末转折' : '新增场末转折' }}
                  </button>
                  <button v-if="turn" @click="saveTurn(true)">解除转折</button>
                </template>
                <p v-else>请先在动态关系中新建关系线。</p>
              </template>
              <template v-if="tab === 'outline'">
                <button @click="revising = current.id">预览相关改动 / 局部改稿</button>
                <label
                  >场景标题<input v-model="outline.title" :disabled="current.status === 'locked'"
                /></label>
                <label
                  >一句提纲<textarea
                    rows="4"
                    placeholder="谁做什么，导致什么结果"
                    v-model="outline.summary"
                    :disabled="current.status === 'locked'"
                  />
                </label>
                <label
                  >张力<select v-model="outline.tension" :disabled="current.status === 'locked'">
                    <option :value="0">未设</option>
                    <option v-for="n in 5" :key="n" :value="n">{{ n }}</option>
                  </select></label
                >
                <button
                  v-if="current.status !== 'locked'"
                  @click="preview({ op: 'outline', sceneId: current.id, parts: [outline] })"
                >
                  预览提纲调整
                </button>
                <p v-else>已锁定，请在大纲中解锁后再编辑。</p>
              </template>
              <template v-if="tab === 'quote'">
                <p>{{ current.binding }} · {{ current.bodyStart }}–{{ current.bodyEnd }}</p>
                <blockquote>{{ current.quote || '暂无可核实的原文' }}</blockquote>
                <button v-if="current.binding === '已绑定'" :disabled="dirty" @click="locate(current)">
                  定位原文
                </button>
                <button :disabled="dirty || !page.body" @click="split = { target: current }">
                  核实 / 重新绑定
                </button>
                <button
                  v-if="current.binding !== '未绑定'"
                  @click="preview({ op: 'unbind', sceneId: current.id })"
                >
                  解除范围
                </button>
                <p v-for="g in page.gaps" :key="g.start">未覆盖 · {{ g.start }}–{{ g.end }}</p>
              </template>
            </template>
            <p v-else>正文未绑定时只显示待归场事件。已有场景会按场序列在这里。</p>
          </aside>
        </div>
      </template>
      <div class="overlay" v-if="split || candidate" @keydown.esc.stop="candidate = undefined">
        <SceneSplit
          v-if="split"
          v-show="!candidate"
          :initial="split.initial"
          :target="split.target"
          :body="page.body || ''"
          :busy="busy"
          :error="error"
          @close="split = undefined"
          @preview="preview"
        />
        <div v-if="candidate" class="confirmation">
          <RelationPreview :candidate="candidate" @cancel="candidate = undefined" @done="request++" />
        </div>
      </div>
    </template>
    <Teleport to="body">
      <RevisionPanel
        v-if="revising"
        :scene="revising"
        :chapter="chapter"
        :through="through"
        :dirty="dirty"
        :seed="outline.summary"
        @go="goImpact"
        @close="revising = ''"
        @refresh="request++"
      />
    </Teleport>
  </section>
</template>
<style scoped>
.strip {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
header,
.tabs {
  display: flex;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
  padding: 9px;
  border-bottom: 1px solid var(--line);
}
header small {
  margin-right: auto;
}
button,
input,
select,
textarea {
  font: inherit;
  color: var(--ink);
  padding: 6px 8px;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: 6px;
  max-width: 100%;
  margin: 2px;
}
button {
  cursor: pointer;
}
button:hover,
[aria-pressed='true'],
article[aria-current='true'] {
  background: #f7eade;
  color: var(--seal);
}
.primary {
  background: var(--seal);
  color: white;
  margin-top: 10px;
}
button:disabled {
  opacity: 0.45;
}
small {
  color: var(--muted);
}
.warn,
[role='alert'] {
  color: var(--seal);
  padding: 0 10px;
}
.tension {
  padding: 6px 14px;
  overflow: auto;
  flex: none;
  border-bottom: 1px solid var(--line);
}
svg {
  display: block;
  min-width: 100%;
  font-size: 11px;
  fill: var(--muted);
}
g,
article {
  cursor: pointer;
}
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(260px, 1fr);
  min-height: 0;
  flex: 1;
}
.cards,
aside {
  overflow: auto;
  padding: 14px;
  overflow-wrap: anywhere;
}
aside {
  border-left: 1px solid var(--line);
}
article,
.entry {
  border: 1px solid var(--line);
  padding: 12px;
  margin-bottom: 10px;
  border-radius: 10px;
}
article[aria-current='true'] {
  border-color: var(--seal);
}
.title {
  background: none;
  font-weight: bold;
  padding: 0;
  border: none;
  margin-right: 10px;
}
.tag {
  display: block;
}
label,
input,
select,
textarea {
  display: block;
  width: 100%;
  margin: 10px 0;
}
.tabs {
  padding: 10px 0;
  margin-bottom: 12px;
  gap: 2px;
}
.overlay {
  position: absolute;
  inset: 0;
  background: #231a1355;
  z-index: 25;
  display: grid;
  place-items: center;
  padding: 12px;
  grid-template-rows: minmax(0, 1fr);
}
.confirmation {
  overflow: auto;
  width: min(500px, 100%);
  max-height: 100%;
}
@container (max-width:600px) {
  .columns {
    display: block;
    overflow: auto;
  }
  .cards {
    max-height: 260px;
  }
  aside {
    border-top: 1px solid var(--line);
  }
}
</style>
