<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useReadAloud } from '../../composables/useReadAloud'
import {
  KINDLE_AA_PX,
  KINDLE_LINE,
  KINDLE_PW4,
  READ_PAGE,
  clampFontSize,
  clampLineHeight,
  contentBox,
  createPageMeasurer,
  kindleAaIndex,
  pageIndexForOffset,
  paginateBody,
  splitSentences,
  type PageSlice,
} from '../../lib/paginate'

const TYPE_KEY = 'ne.readType'

function loadTypePrefs() {
  try {
    const raw = localStorage.getItem(TYPE_KEY)
    if (!raw) return { fontSize: READ_PAGE.fontSize, lineHeight: READ_PAGE.lineHeight }
    const v = JSON.parse(raw) as { fontSize?: number; lineHeight?: number }
    return {
      fontSize: clampFontSize(v.fontSize ?? READ_PAGE.fontSize),
      lineHeight: clampLineHeight(v.lineHeight ?? READ_PAGE.lineHeight),
    }
  } catch {
    return { fontSize: READ_PAGE.fontSize, lineHeight: READ_PAGE.lineHeight }
  }
}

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
const paperEl = ref<HTMLElement | null>(null)
const pageTextEl = ref<HTMLElement | null>(null)
const stage = ref<HTMLDivElement | null>(null)
let measurer: ReturnType<typeof createPageMeasurer> | null = null
const scale = ref(1)
const pages = ref<PageSlice[]>([])
const page = ref(0)
const edgeHint = ref('')
const typePrefs = loadTypePrefs()
const fontSize = ref(typePrefs.fontSize)
const lineHeight = ref(typePrefs.lineHeight)
const aaIndex = computed(() => kindleAaIndex(fontSize.value))
const {
  speaking,
  paused,
  rate,
  continuous,
  engine,
  voiceURI,
  edgeVoice,
  voices,
  edgeVoices,
  edgeAvailable,
  ttsHint,
  sentenceIndex,
  hasZh,
  speakSentences,
  pause,
  resume,
  stop,
  unlockPlayback,
} = useReadAloud()

function persistType() {
  localStorage.setItem(
    TYPE_KEY,
    JSON.stringify({ fontSize: fontSize.value, lineHeight: lineHeight.value }),
  )
}

function relayout(keepOffset = false) {
  if (!measurer) return
  const hint = keepOffset
    ? pages.value[page.value]?.from ?? props.highlightOffset ?? props.cursorRune
    : props.highlightOffset ?? props.cursorRune
  const box = contentBox(KINDLE_PW4)
  measurer.apply({
    width: box.width,
    fontSize: fontSize.value,
    lineHeight: lineHeight.value,
    fontFamily: READ_PAGE.fontFamily,
  })
  const next = paginateBody(props.body || '', (t) => measurer!.measure(t), box.height)
  pages.value = next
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
const speakSlot = computed(() => {
  let n = -1
  return sentences.value.map((s) => (s.speak ? ++n : -1))
})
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
  fontSize: `${fontSize.value}px`,
  lineHeight: String(lineHeight.value),
  letterSpacing: 'normal',
  fontFamily: READ_PAGE.fontFamily,
}))

function setAa(i: number) {
  const px = KINDLE_AA_PX[i]
  if (px == null) return
  fontSize.value = px
}

function setLinePreset(kind: keyof typeof KINDLE_LINE) {
  lineHeight.value = KINDLE_LINE[kind]
}

function onFontSlider(e: Event) {
  const el = e.target as HTMLInputElement
  fontSize.value = clampFontSize(Number(el.value))
}

function onLineSlider(e: Event) {
  const el = e.target as HTMLInputElement
  lineHeight.value = clampLineHeight(Number(el.value))
}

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
  if (e.key === 'ArrowLeft' || e.key === 'ArrowUp' || e.key === 'PageUp') {
    e.preventDefault()
    go(-1)
  } else if (e.key === 'ArrowRight' || e.key === 'ArrowDown' || e.key === ' ' || e.key === 'PageDown') {
    e.preventDefault()
    go(1)
  }
}

function speakableOf(pageText: string) {
  return splitSentences(pageText)
    .filter((s) => s.speak)
    .map((s) => s.text)
}

async function startAloud() {
  const start = speakableOf(current.value?.text || '')
  if (!start.length) return
  await speakSentences(
    start,
    async () => {
      if (!continuous.value) return null
      if (page.value >= pages.value.length - 1) return null
      page.value += 1
      emitPageCursor()
      await nextTick()
      return speakableOf(pages.value[page.value]?.text || '')
    },
    () => {
      if (!continuous.value) return []
      if (page.value >= pages.value.length - 1) return []
      return speakableOf(pages.value[page.value + 1]?.text || '')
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
  unlockPlayback()
  void startAloud()
}

let ro: ResizeObserver | null = null
onMounted(() => {
  measurer = createPageMeasurer()
  window.addEventListener('keydown', onKey)
  nextTick(() => {
    relayout(false)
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
  measurer?.destroy()
  measurer = null
})

watch(
  () => [props.body, props.chapterId],
  () => {
    stop()
    nextTick(() => relayout(false))
  },
)

watch([fontSize, lineHeight], () => {
  persistType()
  nextTick(() => relayout(true))
})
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
        人声
        <select v-model="engine" title="朗读引擎">
          <option value="edge" :disabled="!edgeAvailable">神经语音（推荐）</option>
          <option value="browser">本机系统语音</option>
        </select>
      </label>
      <label class="read-opt">
        语速
        <input v-model.number="rate" type="range" min="0.8" max="1.4" step="0.1" />
        {{ Number(rate).toFixed(1) }}
      </label>
      <select v-if="engine === 'edge' && edgeAvailable" v-model="edgeVoice" class="read-voice" title="神经发音人">
        <option v-for="v in edgeVoices" :key="v.id" :value="v.id">{{ v.label }}</option>
      </select>
      <select v-else v-model="voiceURI" class="read-voice" title="本机语音">
        <option v-if="!voices.length" value="">本机暂无语音</option>
        <option v-for="v in voices" :key="v.voiceURI" :value="v.voiceURI">
          {{ v.name }} ({{ v.lang }})
        </option>
      </select>
      <span v-if="ttsHint" class="hint">{{ ttsHint }}</span>
      <span v-else-if="engine === 'browser' && !hasZh" class="hint">未检测到中文语音包，请改用神经语音或安装系统中文包。</span>
      <span class="read-type-sep" />
      <label class="read-opt" title="对齐 Kindle PW4 Aa 档，出厂为 4">
        字号 Aa{{ aaIndex + 1 }}
        <input
          :value="fontSize"
          type="range"
          min="16"
          max="42"
          step="1"
          @input="onFontSlider"
        />
        {{ fontSize }}px
      </label>
      <span class="aa-row">
        <button
          v-for="(px, i) in KINDLE_AA_PX"
          :key="px"
          class="ghost aa-chip"
          type="button"
          :class="{ active: aaIndex === i }"
          :title="`Kindle Aa ${i + 1}（${px}px @300ppi）`"
          @click="setAa(i)"
        >
          {{ i + 1 }}
        </button>
      </span>
      <label class="read-opt" title="对齐 Kindle 行距：紧 1.2 / 中 1.4 / 疏 1.8">
        行距
        <input
          :value="lineHeight"
          type="range"
          min="1.2"
          max="2"
          step="0.1"
          @input="onLineSlider"
        />
        {{ Number(lineHeight).toFixed(1) }}
      </label>
      <button class="ghost aa-chip" type="button" :class="{ active: lineHeight === KINDLE_LINE.tight }" @click="setLinePreset('tight')">
        紧
      </button>
      <button class="ghost aa-chip" type="button" :class="{ active: lineHeight === KINDLE_LINE.default }" @click="setLinePreset('default')">
        中
      </button>
      <button class="ghost aa-chip" type="button" :class="{ active: lineHeight === KINDLE_LINE.loose }" @click="setLinePreset('loose')">
        疏
      </button>
    </div>
    <div ref="viewport" class="read-viewport">
      <p v-if="!body.trim()" class="hint read-empty">本章还没有正文。</p>
      <div v-else class="read-frame" :style="frameStyle">
        <div class="read-device" :style="deviceStyle">
          <article ref="paperEl" class="read-paper" :style="pageStyle">
            <p ref="pageTextEl" class="read-page-text">
              <span
                v-for="(s, i) in sentences"
                :key="i"
                :class="{ speaking: speakSlot[i] === sentenceIndex }"
                >{{ s.text }}</span
              >
            </p>
          </article>
          <button class="read-hot left" type="button" aria-label="上一页" @click="go(-1)" />
          <button class="read-hot right" type="button" aria-label="下一页" @click="go(1)" />
        </div>
      </div>
    </div>
    <div class="read-pager">
      <div class="read-pager-cluster">
        <button class="ghost" type="button" :disabled="page <= 0" @click="go(-1)">◀</button>
        <span class="read-pager-label">{{ pageLabel }}</span>
        <button class="ghost" type="button" :disabled="page >= pages.length - 1" @click="go(1)">▶</button>
      </div>
      <span v-if="edgeHint" class="hint">{{ edgeHint }}</span>
    </div>
  </div>
</template>
