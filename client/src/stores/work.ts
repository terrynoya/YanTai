import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, type Character, type Chapter, type Page, type Relation, type WorkBundle } from '../api'

export const useWorkStore = defineStore('work', () => {
  const bundle = ref<WorkBundle | null>(null)
  const canvasRevision = ref<import('../components/story-canvas/revision').Revision>()
  const canvasSplit = ref<import('../components/story-canvas/relation').Preview>()
  const storyCanvasView = ref<{
    sceneRevision?: string
    dirty?: boolean
    sceneLens?: boolean
    causeId?: string
    sceneId?: string
    relationLens?: boolean
    relationId?: string
    scope: 'through' | 'author'
    throughChapterId: string
    browseChapterId: string
    fromChapterId: string
    focusIds: string[]
    eventId: string
    includePlans: boolean
    viewRevision: string
  }>()
  const timelineView = ref<{ chapterId?: string; eventId?: string; mode: string; axis: string }>()
  const relationView = ref<{ relationId?: string; characterId?: string; chapterId?: string }>()
  const pageId = ref('')
  const chapterId = ref('')
  const highlightLabels = ref<string[]>([])
  const highlightOffset = ref<number | null>(null)
  const focusCastId = ref('')
  const cursorRune = ref<number | null>(null)
  const midView = ref<'storyCanvas' | 'canvas' | 'write' | 'timeline' | 'structure' | 'storyboard' | 'cast' | 'setup'>('cast')
  const readMode = ref(false)
  const error = ref('')

  const page = computed(() => bundle.value?.pages.find((p) => p.id === pageId.value) || bundle.value?.pages[0])
  const chapter = computed(() => bundle.value?.chapters.find((c) => c.id === chapterId.value) || bundle.value?.chapters[0])
  const characters = computed(() => bundle.value?.characters ?? [])
  const relations = computed(() => (bundle.value?.relations ?? []).map(rel => {
    const latest = rel.stages?.at(-1)
    return latest ? { ...rel, kind: latest.value, note: latest.note || '' } : rel
  }))

  async function load(id: string) {
    error.value = ''
    const keepCh = chapterId.value
    const keepPage = pageId.value
    bundle.value = await api.get<WorkBundle>(`/api/v1/works/${id}`)
    pageId.value = bundle.value.pages.find((p) => p.id === keepPage)?.id || bundle.value.pages[0]?.id || ''
    chapterId.value = bundle.value.chapters.find((c) => c.id === keepCh)?.id || bundle.value.chapters[0]?.id || ''
    highlightLabels.value = []
    highlightOffset.value = null
    focusCastId.value = ''
    cursorRune.value = null
  }

  // Agent metadata writes must preserve live editor objects, including unsaved prose.
  async function refreshMetadata(id: string) {
    const next = await api.get<WorkBundle>(`/api/v1/works/${id}`)
    if (bundle.value?.id !== id) return
    const local = new Map(bundle.value.chapters.map(ch => [ch.id, ch]))
    next.chapters = next.chapters.map(ch => local.get(ch.id) ?? ch)
    bundle.value = next
  }

  function replaceChar(ch: Character) {
    if (!bundle.value) return
    const i = bundle.value.characters.findIndex((x) => x.id === ch.id)
    if (i >= 0) bundle.value.characters[i] = ch
    else bundle.value.characters.push(ch)
  }

  function replaceRel(rel: Relation) {
    if (!bundle.value) return
    const list = bundle.value.relations ||= []
    const index = list.findIndex(r => r.id === rel.id)
    if (index < 0) list.push(rel)
    else list[index] = rel
  }

  function replaceChapter(ch: Chapter) {
    if (!bundle.value) return
    const i = bundle.value.chapters.findIndex((x) => x.id === ch.id)
    if (i >= 0) bundle.value.chapters[i] = ch
    else bundle.value.chapters.push(ch)
  }

  function appearancesOf(characterId: string) {
    const list = (bundle.value?.appearances || []).filter((a) => a.characterId === characterId)
    return [...list].sort((a, b) => a.idx - b.idx)
  }

  function jumpTo(chapterIdNext: string, labels: string[], offset?: number | null) {
    chapterId.value = chapterIdNext
    highlightLabels.value = labels
    highlightOffset.value = offset != null && offset >= 0 ? offset : null
    midView.value = 'write'
    readMode.value = false
  }

  function setFocusCast(id: string | null | undefined) {
    focusCastId.value = id || ''
  }

  function toggleFocusCast(id: string) {
    if (!id) return
    focusCastId.value = focusCastId.value === id ? '' : id
  }

  function setCursorRune(n: number | null | undefined) {
    cursorRune.value = n != null && n >= 0 ? n : null
  }

  function replacePage(p: Page) {
    if (!bundle.value) return
    const i = bundle.value.pages.findIndex((x) => x.id === p.id)
    if (i >= 0) bundle.value.pages[i] = p
    else bundle.value.pages.push(p)
  }

  return {
    bundle,
    pageId,
    canvasRevision,
    canvasSplit,
    storyCanvasView,
    timelineView,
    refreshMetadata,
    relationView,
    chapterId,
    highlightLabels,
    highlightOffset,
    focusCastId,
    cursorRune,
    midView,
    readMode,
    error,
    page,
    chapter,
    characters,
    relations,
    load,
    replaceChar,
    replaceRel,
    replaceChapter,
    replacePage,
    appearancesOf,
    jumpTo,
    setFocusCast,
    toggleFocusCast,
    setCursorRune,
  }
})
