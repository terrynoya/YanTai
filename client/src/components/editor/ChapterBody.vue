<script setup lang="ts">
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { markdown } from '@codemirror/lang-markdown'
import { highlightSelectionMatches, search, searchKeymap } from '@codemirror/search'
import { Compartment, EditorState } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, keymap, ViewPlugin, type ViewUpdate } from '@codemirror/view'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { splitHits } from '../../highlight'

const props = defineProps<{
  body: string
  locked: boolean
  labels: string[]
}>()
const emit = defineEmits<{ 'update:body': [string] }>()
const host = ref<HTMLDivElement | null>(null)
let view: EditorView | null = null
const readOnly = new Compartment()
const hits = new Compartment()
let applying = false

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

function makeState(doc: string) {
  return EditorState.create({
    doc,
    extensions: [
      history(),
      markdown(),
      search(),
      highlightSelectionMatches(),
      keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap]),
      paper,
      EditorView.lineWrapping,
      readOnly.of(EditorState.readOnly.of(props.locked)),
      hits.of(hitPlugin(props.labels)),
      EditorView.updateListener.of((u) => {
        if (!u.docChanged || applying) return
        emit('update:body', u.state.doc.toString())
      }),
    ],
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

function scrollHit() {
  if (!view || !props.labels.length) return
  const pos = firstHit(view.state.doc.toString(), props.labels)
  if (pos < 0) return
  view.dispatch({ effects: EditorView.scrollIntoView(pos, { y: 'center' }) })
}

onMounted(() => {
  if (!host.value) return
  view = new EditorView({ state: makeState(props.body || ''), parent: host.value })
  scrollHit()
})

onBeforeUnmount(() => {
  view?.destroy()
  view = null
})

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
</script>

<template>
  <div ref="host" class="editor-scroll cm-host" />
</template>
