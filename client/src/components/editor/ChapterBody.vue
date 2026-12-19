<script setup lang="ts">
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { markdown } from '@codemirror/lang-markdown'
import { highlightSelectionMatches, search, searchKeymap } from '@codemirror/search'
import { Compartment, EditorState } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, keymap, ViewPlugin, type ViewUpdate } from '@codemirror/view'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { bodyOffset } from '../timeline/chapterNodes'
import { splitHits } from '../../highlight'

const props = defineProps<{
  body: string
  dirty?: boolean
  locked: boolean
  labels: string[]
  scrollOffset?: number | null
}>()
const emit = defineEmits<{
  'update:body': [string]
  event: [payload: { start: number; quote: string; hash: string }]
  cite: [payload: { from: number; to: number; text: string }]
  viewport: [payload: { topOffset: number; midOffset: number; bottomOffset: number }]
  cursor: [offset: number]
}>()
const host = ref<HTMLDivElement | null>(null)
let view: EditorView | null = null
const readOnly = new Compartment()
const hits = new Compartment()
let applying = false
let scrollRaf = 0
let scrollQuietUntil = 0

function noteExternalJump() {
  scrollQuietUntil = Date.now() + 450
}

const citeBtn = ref<{ show: boolean; top: number; left: number; from: number; to: number; text: string }>({
  show: false,
  top: 0,
  left: 0,
  from: 0,
  to: 0,
  text: '',
})

const paper = EditorView.theme({
  '&': { height: '100%', background: 'transparent', fontSize: '15px' },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': {
    fontFamily: "'Source Han Serif SC', 'Noto Serif SC', 'Songti SC', 'SimSun', serif",
    lineHeight: '1.9',
    overflow: 'auto',
  },
  '.cm-content': { padding: '14px 18px', caretColor: 'var(--ink)' },
  '.cm-gutters': { display: 'none' },
  '.cm-hit': { background: '#f3d5a0', borderRadius: '2px' },
})

function hitDeco(doc: string, labels: string[]) {
  const ranges: ReturnType<Decoration['range']>[] = []
  let pos = 0
  for (const s of splitHits(doc, labels)) {
    const to = pos + s.text.length
    if (s.hit) ranges.push(Decoration.mark({ class: 'cm-hit' }).range(pos, to))
    pos = to
  }
  return Decoration.set(ranges)
}

function hitPlugin(labels: string[]) {
  return ViewPlugin.fromClass(
    class {
      deco: DecorationSet
      constructor(v: EditorView) {
        this.deco = hitDeco(v.state.doc.toString(), labels)
      }
      update(u: ViewUpdate) {
        if (u.docChanged) this.deco = hitDeco(u.state.doc.toString(), labels)
      }
    },
    { decorations: (v) => v.deco },
  )
}

function hideCite() {
  citeBtn.value.show = false
}

function syncCite(v: EditorView) {
  const sel = v.state.selection.main
  if (sel.empty || sel.to - sel.from < 2) {
    hideCite()
    return
  }
  const text = v.state.sliceDoc(sel.from, sel.to)
  if (!text.trim()) {
    hideCite()
    return
  }
  const start = v.coordsAtPos(sel.from)
  const wrap = host.value?.getBoundingClientRect()
  if (!start || !wrap) {
    hideCite()
    return
  }
  citeBtn.value = {
    show: true,
    top: start.top - wrap.top < 40 ? start.bottom - wrap.top + 4 : start.top - wrap.top - 40,
    left: Math.min(Math.max(8, start.left - wrap.left), wrap.width - 275),
    from: sel.from,
    to: sel.to,
    text,
  }
}

function makeEvent() {
  if (!view) return
  const { from, text } = citeBtn.value
  const start = bodyOffset(props.body, posToRuneOffset(view.state.doc.toString(), from))
  const end = bodyOffset(props.body, posToRuneOffset(view.state.doc.toString(), from + text.length))
  emit('event', { start, quote: Array.from(props.body).slice(start, end).join(''), hash: '' })
  hideCite()
}

function citeSelection() {
  if (!citeBtn.value.show) return
  emit('cite', { from: citeBtn.value.from, to: citeBtn.value.to, text: citeBtn.value.text })
  hideCite()
}

function makeState(doc: string) {
  return EditorState.create({
    doc,
    extensions: [
      history(),
      markdown(),
      search(),
      highlightSelectionMatches(),
      keymap.of([
        ...defaultKeymap,
        ...historyKeymap,
        ...searchKeymap,
        {
          key: 'Mod-Shift-c',
          run: (v) => {
            syncCite(v)
            if (citeBtn.value.show) citeSelection()
            return true
          },
        },
      ]),
      paper,
      EditorView.lineWrapping,
      readOnly.of(EditorState.readOnly.of(props.locked)),
      hits.of(hitPlugin(props.labels)),
      EditorView.updateListener.of((u) => {
        if (u.docChanged && !applying) emit('update:body', u.state.doc.toString())
        if (u.selectionSet || u.docChanged) {
          syncCite(u.view)
          emit('cursor', posToRuneOffset(u.state.doc.toString(), u.state.selection.main.head))
        }
      }),
      EditorView.domEventHandlers({
        blur: () => {
          window.setTimeout(hideCite, 180)
        },
      }),
    ],
  })
}

function runeOffsetToPos(text: string, runeOff: number) {
  if (runeOff <= 0) return 0
  let i = 0
  let r = 0
  while (i < text.length && r < runeOff) {
    const cp = text.codePointAt(i) || 0
    i += cp > 0xffff ? 2 : 1
    r++
  }
  return Math.min(i, text.length)
}

function posToRuneOffset(text: string, pos: number) {
  if (pos <= 0) return 0
  const slice = text.slice(0, Math.min(pos, text.length))
  return [...slice].length
}

function emitViewport() {
  if (!view || Date.now() < scrollQuietUntil) return
  const scroller = view.scrollDOM
  const rect = scroller.getBoundingClientRect()
  const doc = view.state.doc.toString()
  const sample = (y: number) => {
    const pos = view!.posAtCoords({ x: rect.left + Math.min(40, rect.width / 2), y })
    if (pos == null) return 0
    return posToRuneOffset(doc, pos)
  }
  emit('viewport', {
    topOffset: sample(rect.top + 8),
    midOffset: sample(rect.top + rect.height * 0.35),
    bottomOffset: sample(rect.bottom - 8),
  })
}

function onScroll() {
  if (scrollRaf) return
  scrollRaf = requestAnimationFrame(() => {
    scrollRaf = 0
    emitViewport()
  })
}

function firstHit(doc: string, labels: string[]) {
  let pos = 0
  for (const s of splitHits(doc, labels)) {
    if (s.hit) return pos
    pos += s.text.length
  }
  return -1
}

function scrollHit(quote = '', resume = false) {
  if (!view) return
  const doc = view.state.doc.toString()
  let pos = -1
  if (props.scrollOffset != null && props.scrollOffset >= 0) {
    pos = runeOffsetToPos(doc, props.scrollOffset)
  } else if (props.labels.length) {
    pos = firstHit(doc, props.labels)
  }
  if (pos < 0) return
  noteExternalJump()
  if (quote) view.focus()
  const size = quote.length || ((doc.codePointAt(pos) || 0) > 0xffff ? 2 : 1)
  const scroll = resume
    ? EditorView.scrollIntoView(pos, { y: 'start', yMargin: Math.round(view.scrollDOM.clientHeight * 0.35) })
    : EditorView.scrollIntoView(pos, { y: 'center' })
  view.dispatch({
    selection: { anchor: pos, head: Math.min(pos + size, doc.length) },
    effects: scroll,
  })
}

onMounted(() => {
  if (!host.value) return
  view = new EditorView({ state: makeState(props.body || ''), parent: host.value })
  view.scrollDOM.addEventListener('scroll', onScroll, { passive: true })
  scrollHit()
  emitViewport()
})

onBeforeUnmount(() => {
  view?.scrollDOM.removeEventListener('scroll', onScroll)
  if (scrollRaf) cancelAnimationFrame(scrollRaf)
  view?.destroy()
  view = null
})

function readingPosition() {
  if (!view) return
  return { top: view.scrollDOM.scrollTop, width: view.scrollDOM.clientWidth }
}
function resumeReading(position: { top: number; width: number }) {
  if (view && view.scrollDOM.clientWidth === position.width) {
    noteExternalJump()
    view.scrollDOM.scrollTop = position.top
  }
}
function selectedRange() {
  if (!view || view.state.selection.main.empty) return
  const { from, to } = view.state.selection.main
  const doc = view.state.doc.toString()
  return { start: bodyOffset(props.body, posToRuneOffset(doc, from)), end: bodyOffset(props.body, posToRuneOffset(doc, to)) }
}
defineExpose({ selectedRange, noteExternalJump, scrollHit, readingPosition, resumeReading })

watch(
  () => props.body,
  (next) => {
    if (!view || view.state.doc.toString() === next) return
    applying = true
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: next || '' } })
    applying = false
  },
)

watch(
  () => props.locked,
  (locked) => {
    view?.dispatch({ effects: readOnly.reconfigure(EditorState.readOnly.of(locked)) })
  },
)

watch(
  () => props.labels.join('|'),
  () => {
    if (!view) return
    view.dispatch({ effects: hits.reconfigure(hitPlugin(props.labels)) })
    scrollHit()
  },
)

watch(
  () => props.scrollOffset,
  () => scrollHit(),
)
</script>

<template>
  <div class="cm-wrap">
    <div v-if="citeBtn.show" class="cite-float" :style="{ top: citeBtn.top + 'px', left: citeBtn.left + 'px' }" @mousedown.prevent>
      <button type="button" @click="citeSelection">加入引用</button>
      <button type="button" @click="makeEvent">{{ dirty ? '保存草稿并创建事件' : '创建事件' }}</button>
    </div>
    <div ref="host" class="editor-scroll cm-host" />
  </div>
</template>
