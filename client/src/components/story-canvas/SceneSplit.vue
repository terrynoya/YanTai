<script setup lang="ts">
import { ref, onMounted, computed } from 'vue'
import { mergePair, rangeFromSelection, type Card, type Part } from './scenes'
const props = defineProps<{ body: string; target?: Card; initial?: Part[]; error: string; busy: boolean }>()
const emit = defineEmits<{ close: []; preview: [data: object] }>()
const area = ref<HTMLTextAreaElement>()
const parts = ref<Part[]>(props.initial?.map((v) => ({ ...v })) || [])
const chars = Array.from(props.body)
const extent = ref({ start: 0, end: 0 })
function capture() {
  const el = area.value!
  const range = rangeFromSelection(el.value, el.selectionStart, el.selectionEnd)
  // Browsers normalize CRLF to LF inside textareas.
  const index = (n: number) =>
    props.body.includes('\r\n')
      ? Array.from(
          props.body
            .match(/\r\n|[\s\S]/gu)
            ?.slice(0, n)
            .join('') || '',
        ).length
      : n
  extent.value = { start: index(range.start), end: index(range.end) }
}
function add() {
  const { start, end } = extent.value
  if (end <= start) return
  if (props.target) parts.value = []
  parts.value.push({
    start,
    end,
    title: props.target?.title || '场景 ' + (parts.value.length + 1),
    summary: '',
    tension: 0,
  })
  parts.value.sort((a, b) => a.start - b.start)
}
onMounted(() => {
  const s = props.target
  if (s && s.bodyEnd > s.bodyStart && s.bodyEnd <= chars.length) {
    extent.value = { start: s.bodyStart, end: s.bodyEnd }
    add()
  }
})
const valid = computed(
  () =>
    parts.value.length &&
    parts.value.every(
      (p, i) =>
        p.start >= 0 &&
        p.end > p.start &&
        p.end <= chars.length &&
        p.title.trim() &&
        (!i || p.start >= parts.value[i - 1]!.end),
    ),
)
</script>
<template>
  <section class="split" @keydown.esc.stop="emit('close')">
    <header>
      <strong>{{ target ? '核实绑定 · ' + target.title : '旧稿拆场' }}</strong
      ><button @click="emit('close')">关闭</button>
    </header>
    <small>在已保存正文中框选，可反复添加。起止位置按字符计数，包含起点，不含终点。</small>
    <textarea
      ref="area"
      :value="body"
      readonly
      aria-label="已保存正文"
      @select="capture"
      @keyup="capture"
      @mouseup="capture"
    />
    <button @click="add" :disabled="extent.start >= extent.end">
      {{ target ? '改用选区' : '加入选区' }} · {{ extent.start }}–{{ extent.end }}
    </button>
    <article v-for="(p, i) in parts" :key="i">
      <input aria-label="场景标题" v-model="p.title" :disabled="!!target" />
      <input type="number" aria-label="起点" v-model.number="p.start" min="0" /> 至
      <input type="number" aria-label="终点" v-model.number="p.end" :max="chars.length" />
      <template v-if="!target"
        ><select aria-label="张力" v-model="p.tension">
          <option :value="0">张力未设</option>
          <option v-for="n in 5" :value="n" :key="n">张力 {{ n }}</option>
        </select>
        <input class="summary" placeholder="谁做什么，导致什么结果" v-model="p.summary"
      /></template>
      <p>
        「{{ chars.slice(p.start, Math.min(p.start + 16, p.end)).join('') }} …
        {{ chars.slice(Math.max(p.start, p.end - 16), p.end).join('') }}」
      </p>
      <button v-if="parts[i + 1]" @click="parts = mergePair(parts, i)">合并下一场</button>
      <button @click="parts.splice(i, 1)">移除选区</button>
    </article>
    <p v-if="parts.length && !valid">请检查标题、越界和重叠范围。</p>
    <p role="alert" v-if="error">{{ error }}</p>
    <button
      class="primary"
      :disabled="!valid || busy"
      @click="emit('preview', { op: target ? 'bind' : 'split', sceneId: target?.id, parts })"
    >
      预览绑定 · 不改正文
    </button>
  </section>
</template>
<style scoped>
.split {
  padding: 16px;
  background: var(--panel);
  overflow: auto;
  max-height: 100%;
  width: min(760px, 100%);
  border-radius: 12px;
}
header {
  display: flex;
  justify-content: space-between;
}
textarea {
  width: 100%;
  height: 27vh;
  display: block;
  line-height: 1.85;
  margin: 12px 0;
  white-space: pre-wrap;
}
article {
  border-top: 1px solid var(--line);
  padding: 12px 0;
  margin-top: 10px;
}
input[type='number'] {
  width: 80px;
}
.summary {
  display: block;
  width: 100%;
}
button,
input,
textarea,
select {
  font: inherit;
  padding: 6px;
  margin: 3px 2px;
  border-radius: 6px;
  border: 1px solid var(--line);
  background: var(--panel);
  color: var(--ink);
}
.primary {
  background: var(--seal);
  color: white;
}
[role='alert'] {
  color: var(--seal);
}
</style>
