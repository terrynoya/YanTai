<script setup lang="ts">
import { computed, nextTick, onUnmounted, reactive, ref, watch, watchEffect } from 'vue'
import { api, type Character, type Chapter, type Relation, type RelationStage } from '../../api'
import { useCitationStore } from '../../stores/citation'
import { useWorkStore } from '../../stores/work'
import type { Relationship, Scope } from './relations'

const props = defineProps<{
  visible: boolean
  links: Relationship[]
  people: Character[]
  scope: Scope
  chapter?: Chapter
}>()
const emit = defineEmits<{ changed: []; chapter: [id: string]; range: [id: string]; profiles: [] }>()
const work = useWorkStore()
const citations = useCitationStore()
const all = computed(() => work.characters.filter((c) => c.status !== 'ignored'))
const names = computed(() => new Map(all.value.map((c) => [c.id, c.name])))
const chapters = computed(() => work.bundle?.chapters || [])
const person = ref('')
const selected = ref('')
const items = computed(() =>
  props.links.filter((r) => !person.value || r.fromId === person.value || r.toId === person.value),
)
const active = computed(() => items.value.find((r) => r.id === selected.value) || items.value[0])
function focus(id: string, relation = '') {
  person.value = id
  selected.value = relation
}
defineExpose({ focus })
watchEffect(() => {
  work.relationView = props.visible ? {
    relationId: active.value?.id, characterId: person.value || undefined,
    chapterId: props.scope === 'all' ? undefined : props.chapter?.id,
  } : undefined
})
onUnmounted(() => { work.relationView = undefined })
watch(
  () => props.people,
  (people) => {
    if (!people.some((c) => c.id === person.value)) person.value = ''
  },
)
const dialog = ref<HTMLDialogElement>()
const form = reactive({ fromId: '', toId: '', chapterId: '', kind: '', note: '', replaceId: '' })
const editing = ref('')
const busy = ref(false)
const error = ref('')
const label = (r: Relation) => names.value.get(r.fromId) + ' → ' + names.value.get(r.toId)
const when = (s: RelationStage) => (s.chapterId ? '第 ' + s.fromChapter + ' 章' : '全书初始')
const sameChapter = computed(() =>
  work.bundle?.relations
    ?.find((r) => r.id === editing.value)
    ?.stages?.find((s) => s.chapterId === form.chapterId),
)
function start(r?: Relationship, stage?: RelationStage) {
  const latest = r?.history.at(-1)?.fromChapter || 0
  const suggested =
    r && props.scope === 'all' && (props.chapter?.idx || 0) <= latest
      ? chapters.value.find((c) => c.idx > latest)?.id
      : undefined
  editing.value = r?.id || ''
  error.value = ''
  Object.assign(form, {
    fromId: r?.fromId || person.value || all.value[0]?.id || '',
    toId: r?.toId || '',
    chapterId: stage?.chapterId || suggested || (r || props.scope !== 'all' ? props.chapter?.id : '') || '',
    kind: stage?.value || '',
    note: stage?.note || '',
    replaceId: stage?.id || '',
  })
  if (!dialog.value?.open) dialog.value?.showModal()
}
function cite(r: Relation) {
  citations.upsert({ id: 'rel:' + r.id, kind: 'relation', label: label(r) + ' · ' + r.kind })
}
async function submit() {
  const workId = work.bundle?.id
  if (!workId || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const path =
      '/api/v1/works/' + workId + '/relations' + (editing.value ? '/' + editing.value + '/stages' : '')
    const result = await api.post<Relation>(path, { ...form })
    if (work.bundle?.id !== workId) return
    work.replaceRel(result)
    if (props.scope !== 'all') emit('range', form.chapterId)
    if (person.value !== result.fromId && person.value !== result.toId) person.value = ''
    selected.value = result.id
    dialog.value?.close()
    emit('changed')
    await nextTick()
    if (active.value?.id === result.id && citations.items.some((c) => c.id === 'rel:' + result.id))
      cite(active.value)
  } catch (e: any) {
    error.value = e.message || '保存失败'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="history">
    <div class="actions">
      <select v-model="person" aria-label="筛选关系人物">
        <option value="">所有人物</option>
        <option v-for="p in people" :key="p.id" :value="p.id">{{ p.name }}</option>
      </select>
      <span class="hint">{{ items.length }} 条关系</span>
      <button v-if="all.length >= 2" @click="start()">＋ 新建关系</button>
      <button v-else @click="emit('profiles')">先添加两名角色</button>
    </div>
    <div class="columns" v-if="active">
      <div class="pairs">
        <button
          v-for="r in items"
          :key="r.id"
          class="ghost pair"
          :class="{ chosen: active.id === r.id }"
          :aria-pressed="active.id === r.id"
          @click="selected = r.id"
        >
          <strong>{{ label(r) }}</strong>
          <span
            ><b>{{ r.kind }}</b> · {{ r.history.at(-1)?.chapterId ? when(r.history.at(-1)!)+'起' : '全书初始' }}</span
          >
          <small v-if="r.changed">本章变化{{ r.offstage ? ' · 有一方或双方未出场' : '' }}</small>
        </button>
      </div>
      <section>
        <div class="actions">
          <strong>{{ label(active) }}</strong>
          <button class="ghost" title="引用时按写作章之前的关系取值" @click="cite(active)">引用关系</button>
          <button v-if="chapters.length" @click="start(active)">记录变化</button>
        </div>
        <p class="hint" v-if="!chapters.length">添加章节后即可记录关系转折。</p>
        <p class="hint" v-else>
          {{ scope === 'all' ? '全书最新' : '第 ' + chapter?.idx + ' 章末' }} · {{ active.kind }}
        </p>
        <ol>
          <li
            v-for="(stage, i) in active.history"
            :key="stage.id"
            :class="{ last: i === active.history.length - 1 }"
          >
            <div class="actions">
              <button
                v-if="stage.chapterId"
                class="ghost"
                title="打开该章正文"
                @click="emit('chapter', stage.chapterId)"
              >
                {{ when(stage) }} ↗
              </button>
              <small v-else>全书初始</small>
              <span v-if="i" class="hint">{{ active.history[i - 1].value }} →</span>
              <strong>{{ stage.value }}</strong>
              <button v-if="stage.id" class="ghost" @click="start(active, stage)">修正</button>
            </div>
            <p v-if="stage.note">{{ stage.note }}</p>
          </li>
        </ol>
      </section>
    </div>
    <p v-else class="hint">此范围内还没有关系。可切换范围，或为两人记录第一段关系。</p>
    <dialog ref="dialog" @cancel="busy && $event.preventDefault()">
      <form @submit.prevent="submit">
        <h3>{{ form.replaceId ? '修正本章关系' : editing ? '记录关系变化' : '新建关系' }}</h3>
        <div class="actions">
          <select v-model="form.fromId" required aria-label="起点角色" :disabled="!!editing">
            <option v-for="p in all" :key="p.id" :value="p.id">{{ p.name }}</option>
          </select>
          →
          <select v-model="form.toId" required aria-label="目标角色" :disabled="!!editing">
            <option disabled value="">选择另一人</option>
            <option v-for="p in all" :key="p.id" :value="p.id" :disabled="p.id === form.fromId">
              {{ p.name }}
            </option>
          </select>
        </div>
        <label
          >生效范围
          <select v-model="form.chapterId" :disabled="!!form.replaceId" :required="!!editing">
            <option v-if="!editing" value="">全书初始设定</option>
            <option v-for="c in chapters" :key="c.id" :value="c.id">第{{ c.idx }}章 {{ c.title }}</option>
          </select>
        </label>
        <p v-if="sameChapter && !form.replaceId" class="hint">
          该章已有「{{ sameChapter.value }}」。请选择其他章，或
          <button type="button" class="ghost" @click="start(active, sameChapter)">修正该章</button>
        </p>
        <label
          >关系状态<input
            v-model.trim="form.kind"
            required
            maxlength="80"
            placeholder="例如 好友、反目、和解"
        /></label>
        <label
          >缘由或关键情节<textarea
            v-model.trim="form.note"
            rows="3"
            placeholder="可选，记录为什么发生变化"
          ></textarea>
        </label>
        <p class="err" v-if="error">{{ error }}</p>
        <div class="actions">
          <button type="button" class="ghost" :disabled="busy" @click="dialog?.close()">取消</button>
          <button
            :disabled="busy || !form.kind || form.fromId === form.toId || (!!sameChapter && !form.replaceId)"
          >
            {{ form.replaceId ? '确认修正' : '保存关系' }}
          </button>
        </div>
      </form>
    </dialog>
  </div>
</template>
<style scoped>
.history {
  padding: 14px;
  container-type: inline-size;
  overflow: auto;
  overflow-wrap: anywhere;
}
.actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.history > .actions > :first-child,
section > .actions > :first-child {
  margin-right: auto;
}
li .actions > :last-child {
  margin-left: auto;
}
li .actions {
  align-items: baseline;
}
select,
input,
textarea {
  max-width: 100%;
  min-width: 0;
  padding: 7px;
  font: inherit;
}
.columns {
  display: grid;
  grid-template-columns: minmax(175px, 34%) minmax(0, 1fr);
  gap: 14px;
  margin-top: 14px;
}
.pair.ghost {
  display: grid;
  width: 100%;
  text-align: left;
  gap: 6px;
  padding: 12px;
  margin-bottom: 6px;
  white-space: normal;
}
.pair.ghost.chosen {
  background: var(--chip);
  box-shadow: inset 3px 0 var(--seal);
}
.pair b,
.last strong,
small {
  color: var(--seal);
}
section,
dialog {
  padding: 16px;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: 10px;
  color: var(--ink);
}
ol {
  padding: 0 0 0 10px;
  list-style: none;
}
li {
  position: relative;
  border-left: 1px solid var(--line);
  padding: 0 0 22px 18px;
}
li::before {
  content: '';
  position: absolute;
  left: -5px;
  top: 10px;
  border: 1px solid var(--seal);
  border-radius: 50%;
  width: 8px;
  height: 8px;
  background: var(--panel);
}
li.last::before {
  background: var(--seal);
}
li p {
  white-space: pre-wrap;
  margin: 6px 0;
}
dialog {
  width: min(440px, 94vw);
}
dialog::backdrop {
  background: #24180d55;
}
label,
form {
  display: grid;
  gap: 8px;
  min-width: 0;
}
form {
  gap: 14px;
}
form select {
  flex: 1;
}
@container (max-width:570px) {
  .columns {
    grid-template-columns: 1fr;
  }
  .pairs {
    max-height: 180px;
    overflow: auto;
  }
}
</style>
