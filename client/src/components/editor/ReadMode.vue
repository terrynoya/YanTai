<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useReadAloud } from '../../composables/useReadAloud'
import {
  KINDLE_PW4,
  READ_PAGE,
  contentBox,
  pageIndexForOffset,
  paginateBody,
  splitSentences,
  type PageSlice,
} from '../../lib/paginate'

const props = defineProps<{
  body: string
  chapterId: string
  highlightOffset?: number | null
  cursorRune?: number | null
}>()

const emit = defineEmits<{
  cursor: [offset: number]
  edge: [dir: 'start' | 'end']
}>()

const viewport = ref<HTMLDivElement | null>(null)
const measureEl = ref<HTMLDivElement | null>(null)
const stage = ref<HTMLDivElement | null>(null)
const scale = ref(1)
const pages = ref<PageSlice[]>([])
const page = ref(0)
const edgeHint = ref('')
const box = contentBox(KINDLE_PW4)
const {
  speaking,
  paused,
  rate,
  continuous,
  voiceURI,
  voices,
  sentenceIndex,
  hasZh,
  speakSentences,
  pause,
  resume,
  stop,
} = useReadAloud()

function measureHeight(text: string) {
  const el = measureEl.value
  if (!el) return 0
  el.textContent = text || '\u200b'
  return el.scrollHeight
}

function relayout() {
  if (!measureEl.value) return
  const next = paginateBody(props.body || '', measureHeight, box.height)
  pages.value = next
  const hint = props.highlightOffset ?? props.cursorRune
  page.value = pageIndexForOffset(next, hint)
  fitScale()
  emitPageCursor()
}

function fitScale() {
  const vp = viewport.value
  if (!vp) return
  const w = Math.max(1, vp.clientWidth - 28)
  const h = Math.max(1, vp.clientHeight - 28)
  scale.value = Math.min(1, w / KINDLE_PW4.width, h / KINDLE_PW4.height)
}

function emitPageCursor() {
  const p = pages.value[page.value]
  if (p) emit('cursor', p.from)
}

const current = computed(() => pages.value[page.value] || null)
const sentences = computed(() => (current.value ? splitSentences(current.value.text) : []))
const pageLabel = computed(() => {
  if (!pages.value.length) return '无正文'
  return `第 ${page.value + 1} / ${pages.value.length} 页`
})
const frameStyle = computed(() => ({
  width: `${KINDLE_PW4.width * scale.value}px`,
  height: `${KINDLE_PW4.height * scale.value}px`,
}))
const deviceStyle = computed(() => ({
  width: `${KINDLE_PW4.width}px`,
  height: `${KINDLE_PW4.height}px`,
  transform: `scale(${scale.value})`,
}))
const pageStyle = computed(() => ({
  padding: `${READ_PAGE.padTop}px ${READ_PAGE.padX}px ${READ_PAGE.padBottom}px`,
  fontSize: `${READ_PAGE.fontSize}px`,
  lineHeight: String(READ_PAGE.lineHeight),
  fontFamily: READ_PAGE.fontFamily,
}))
const measureStyle = computed(() => ({
  width: `${box.width}px`,
  fontSize: `${READ_PAGE.fontSize}px`,
  lineHeight: String(READ_PAGE.lineHeight),
  fontFamily: READ_PAGE.fontFamily,
}))

function showEdge(dir: 'start' | 'end') {
  edgeHint.value = dir === 'start' ? '已到本章第一页' : '已到本章最后一页'
  emit('edge', dir)
  window.setTimeout(() => {
    if (edgeHint.value.startsWith('已到本章')) edgeHint.value = ''
  }, 1400)
}

function go(delta: number) {
  if (!pages.value.length) return
  const next = page.value + delta
  if (next < 0) {
    showEdge('start')
    return
  }
  if (next >= pages.value.length) {
    showEdge('end')
    return
  }
  if (speaking.value) stop()
  page.value = next
  emitPageCursor()
}

function onKey(e: KeyboardEvent) {
  const t = e.target as HTMLElement | null
  if (t && /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return
  if (e.key === 'ArrowLeft') {
    e.preventDefault()
    go(-1)
  } else if (e.key === 'ArrowRight' || e.key === ' ') {
    e.preventDefault()
    go(1)
  }
}

async function startAloud() {
  if (!sentences.value.length) return
  await speakSentences(
    sentences.value.map((s) => s.text),
    async () => {
      if (!continuous.value) return null
      if (page.value >= pages.value.length - 1) return null
      page.value += 1
      emitPageCursor()
      await nextTick()
      return splitSentences(pages.value[page.value]?.text || '').map((s) => s.text)
    },
  )
}

function toggleAloud() {
  if (speaking.value && !paused.value) {
    pause()
    return
  }
  if (speaking.value && paused.value) {
    resume()
    return
  }
  void startAloud()
}

let ro: ResizeObserver | null = null
onMounted(() => {
  window.addEventListener('keydown', onKey)
  nextTick(() => {
    relayout()
    if (viewport.value) {
      ro = new ResizeObserver(() => fitScale())
      ro.observe(viewport.value)
    }
    stage.value?.focus()
  })
})
onUnmounted(() => {
  window.removeEventListener('keydown', onKey)
  ro?.disconnect()
})

watch(
  () => [props.body, props.chapterId],
  () => {
    stop()
    nextTick(relayout)
  },
)
</script>

<template>
  <div ref="stage" class="read-stage" tabindex="0">
    <div class="read-aloud">
      <button type="button" @click="toggleAloud">
        {{ speaking && !paused ? '暂停' : paused ? '继续' : '朗读' }}
      </button>
      <button class="ghost" type="button" :disabled="!speaking" @click="stop()">停止</button>
      <label class="read-opt">
        <input v-model="continuous" type="checkbox" />
        连续
      </label>
      <label class="read-opt">
        语速
        <input v-model.number="rate" type="range" min="0.8" max="1.4" step="0.1" />
        {{ Number(rate).toFixed(1) }}
      </label>
      <select v-model="voiceURI" class="read-voice" title="语音">
        <option v-if="!voices.length" value="">本机暂无语音</option>
        <option v-for="v in voices" :key="v.voiceURI" :value="v.voiceURI">
          {{ v.name }} ({{ v.lang }})
        </option>
      </select>
      <span v-if="!hasZh" class="hint">未检测到中文语音包，朗读可能是外语或无声。</span>
    </div>
    <div ref="viewport" class="read-viewport">
      <p v-if="!body.trim()" class="hint read-empty">本章还没有正文。</p>
      <div v-else class="read-frame" :style="frameStyle">
        <div class="read-device" :style="deviceStyle">
          <article class="read-paper" :style="pageStyle">
            <p class="read-page-text">
              <span v-for="(s, i) in sentences" :key="i" :class="{ speaking: i === sentenceIndex }">{{ s.text }}</span>
            </p>
          </article>
          <button class="read-hot left" type="button" aria-label="上一页" @click="go(-1)" />
          <button class="read-hot right" type="button" aria-label="下一页" @click="go(1)" />
        </div>
      </div>
    </div>
    <div class="read-pager">
      <button class="ghost" type="button" :disabled="page <= 0" @click="go(-1)">◀</button>
      <span>{{ pageLabel }}</span>
      <button class="ghost" type="button" :disabled="page >= pages.length - 1" @click="go(1)">▶</button>
      <span v-if="edgeHint" class="hint">{{ edgeHint }}</span>
      <span class="hint">{{ KINDLE_PW4.label }} · {{ KINDLE_PW4.width }}×{{ KINDLE_PW4.height }}</span>
    </div>
    <div ref="measureEl" class="read-measure" aria-hidden="true" :style="measureStyle" />
  </div>
</template>
