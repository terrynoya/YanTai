<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { api } from '../../api'
import type { Projection } from './projection'
import type { Chapter, Edit, Graph, Preview } from './relation'
import RelationPreview from './RelationPreview.vue'
const props = defineProps<{
  edit: Edit
  data: Projection
  browse: string
  cut: string
  chapters: Chapter[]
  lens: boolean
}>()
const emit = defineEmits<{ close: []; done: [id: string] }>()
const { edge, stage, event, person } = props.edit
const pair = event?.actorIds.length === 2 ? event.actorIds : []
const from = ref(edge?.fromId || person || pair[0] || ''),
  to = ref(edge?.toId || pair[1] || '')
const chapter = ref(stage?.chapterId || props.browse),
  relation = ref(edge?.id || ''),
  kind = ref(stage?.value || ''),
  note = ref(stage?.note || '')
const source = ref(stage?.evidence?.id || event?.id || '')
const base = '/api/v1/works/' + props.data.workId + '/story-canvas'
const graph = ref<Graph>(),
  error = ref(''),
  busy = ref(false),
  candidate = ref<Preview>()
const through = props.lens ? props.browse : props.cut
const choices = props.chapters.slice(
  0,
  through ? props.chapters.findIndex((c) => c.id === through) + 1 : undefined,
)
const available = computed(
  () => graph.value?.edges.filter((e) => e.fromId === from.value && e.toId === to.value) || [],
)
const existing = computed(() =>
  available.value.find((e) => e.id === relation.value)?.stages.find((s) => s.chapterId === chapter.value),
)
const correction = ref(!!stage)
const actors = event?.actorIds || []
const people = ref(props.lens ? ([] as Projection['tracks']) : props.data.tracks)
const events = computed(() =>
  props.data.events.filter((e) => e.source === 'manual' && choices.some((c) => c.id === e.chapterId)),
)
const number = (id: string) => choices.find((c) => c.id === id)?.idx
watch([from, to, graph], () => {
  if (!edge)
    relation.value =
      available.value.length === 1 && event
        ? available.value[0]!.id
        : available.value.length > 1 && event
          ? 'choose'
          : ''
})
watch(existing, () => {
  if (!stage) correction.value = false
})
function swap() {
  ;[from.value, to.value] = [to.value, from.value]
}
onMounted(async () => {
  try {
    if (props.lens) {
      const page = await api.get<Projection>(
        base + '/overview?scope=through&throughChapterId=' + through + '&fromChapterId=' + through,
      )
      people.value = page.tracks
    }
    graph.value = await api.get<Graph>(
      base + '/relations?throughChapterId=' + choices[choices.length - 1]!.id,
    )
  } catch (e: any) {
    error.value = e.message
  }
})
async function preview() {
  busy.value = true
  error.value = ''
  try {
    candidate.value = await api.post<Preview>(base + '/changes/preview', {
      fromId: from.value,
      toId: to.value,
      chapterId: chapter.value,
      relationId: relation.value,
      kind: kind.value.trim(),
      note: note.value.trim(),
      replaceId: correction.value ? stage?.id || existing.value?.id : '',
      eventId: source.value,
      throughChapterId: through,
    })
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="shade" @keydown.esc.stop="emit('close')">
    <div role="dialog" aria-modal="true" aria-label="记录关系变化">
      <RelationPreview
        v-if="candidate"
        :candidate="candidate"
        @cancel="candidate = undefined"
        @done="emit('done', $event)"
      />
      <form v-else @submit.prevent="preview">
        <header>
          <strong>{{ stage ? '修正已有记录' : '记录关系变化' }}</strong
          ><button type="button" @click="emit('close')">关闭</button>
        </header>
        <p v-if="event">
          {{ event.title }} · 参与者
          {{
            people
              .filter((p) => actors.includes(p.id))
              .map((p) => p.name)
              .join('、') || '未标注'
          }}
        </p>
        <div class="pair">
          <select required aria-label="发起角色" v-model="from" :disabled="!!edge">
            <option value="">选择角色</option>
            <option v-for="p in people" :key="p.id" :value="p.id">{{ p.name }}</option>
          </select>
          <button type="button" title="交换方向" :disabled="!!edge" @click="swap">→</button>
          <select required aria-label="指向角色" v-model="to" :disabled="!!edge">
            <option value="">选择角色</option>
            <option v-for="p in people" :key="p.id" :value="p.id" :disabled="p.id === from">
              {{ p.name }}
            </option>
          </select>
        </div>
        <label
          >关系线<select v-model="relation" :disabled="!!edge">
            <option v-if="relation === 'choose'" disabled value="choose">请选择要修改的关系线</option>
            <option value="">新建独立关系线</option>
            <option v-for="(e, i) in available" :key="e.id" :value="e.id">
              {{ i + 1 }} · {{ e.stages.map((s) => s.value).join(' → ') }}
            </option>
          </select></label
        >
        <label
          >生效章<select v-model="chapter" :disabled="!!stage">
            <option v-for="c in choices" :key="c.id" :value="c.id">第 {{ c.idx }} 章末</option>
          </select></label
        >
        <label v-if="existing && !stage" class="check"
          ><input type="checkbox" v-model="correction" />修正本章已有记录「{{
            existing.value
          }}」及其依据</label
        >
        <label>新状态<input v-model="kind" required placeholder="如 怀疑、盟友" /></label>
        <label>变化缘由<textarea v-model="note" rows="2" placeholder="哪些事让态度发生了变化？" /></label>
        <label
          >事件依据<select v-model="source">
            <option value="">独立记录 · 不关联事件</option>
            <option
              v-if="stage?.evidence?.id && !events.some((e) => e.id === stage?.evidence?.id)"
              :value="stage.evidence.id"
            >
              第 {{ stage.evidence.idx }} 章 · {{ stage.evidence.title }}
            </option>
            <option v-for="e in events" :key="e.id" :value="e.id">
              第 {{ number(e.chapterId) }} 章 · {{ e.title }}
            </option>
          </select></label
        >
        <small>可选本页剧情事件。确认保存后才关联，正文保持不变。</small>
        <p role="alert" v-if="error">{{ error }}</p>
        <button
          class="primary"
          :disabled="
            busy ||
            relation === 'choose' ||
            !graph ||
            from === to ||
            !kind.trim() ||
            (!!existing && !correction)
          "
        >
          预览变化
        </button>
      </form>
    </div>
  </div>
</template>
<style scoped>
.shade {
  position: absolute;
  inset: 0;
  background: #1a192951;
  z-index: 30;
  display: grid;
  place-items: center;
  padding: 12px;
}
[role='dialog'] {
  background: var(--panel);
  max-height: 100%;
  width: min(440px, 100%);
  overflow: auto;
  border-radius: 12px;
  box-shadow: var(--shadow);
}
form {
  padding: 20px;
}
header,
.pair {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}
strong {
  font-size: 17px;
}
label {
  display: grid;
  gap: 4px;
  margin: 10px 0;
}
label.check {
  display: flex;
  color: var(--seal);
}
select,
input,
textarea,
button {
  min-width: 0;
  padding: 7px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--panel);
  color: var(--ink);
  font: inherit;
}
select {
  width: 100%;
}
button {
  cursor: pointer;
}
button:disabled {
  opacity: 0.5;
}
.primary {
  background: var(--seal);
  color: white;
  width: 100%;
  margin-top: 14px;
}
small {
  color: var(--muted);
}
[role='alert'] {
  color: var(--seal);
}
</style>
