import { onMounted, onUnmounted, ref, watch } from 'vue'

const STORAGE_KEY = 'ne.workbench.paneWidths'
const LEFT_MIN = 200
const LEFT_MAX = 420
const RIGHT_MIN = 280
const RIGHT_MAX = 560
const MID_MIN = 360

export type PaneWidths = { left: number; right: number }

function loadStored(): PaneWidths {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return { left: 252, right: 380 }
    const v = JSON.parse(raw) as PaneWidths
    return {
      left: clamp(Number(v.left) || 252, LEFT_MIN, LEFT_MAX),
      right: clamp(Number(v.right) || 380, RIGHT_MIN, RIGHT_MAX),
    }
  } catch {
    return { left: 252, right: 380 }
  }
}

function clamp(n: number, min: number, max: number) {
  return Math.min(max, Math.max(min, n))
}

function fitToViewport(left: number, right: number, total: number) {
  let l = clamp(left, LEFT_MIN, LEFT_MAX)
  let r = clamp(right, RIGHT_MIN, RIGHT_MAX)
  const mid = total - l - r
  if (mid < MID_MIN) {
    const deficit = MID_MIN - mid
    const takeL = Math.min(deficit, Math.max(0, l - LEFT_MIN))
    l -= takeL
    const rest = deficit - takeL
    r -= Math.min(rest, Math.max(0, r - RIGHT_MIN))
  }
  return { left: l, right: r }
}

export function usePaneWidths() {
  const widths = ref<PaneWidths>(loadStored())
  const dragging = ref<'left' | 'right' | null>(null)

  function persist() {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(widths.value))
  }

  function applyFit() {
    const total = window.innerWidth
    widths.value = fitToViewport(widths.value.left, widths.value.right, total)
  }

  function startDrag(which: 'left' | 'right', e: PointerEvent) {
    e.preventDefault()
    dragging.value = which
    const startX = e.clientX
    const startLeft = widths.value.left
    const startRight = widths.value.right
    const total = window.innerWidth

    const onMove = (ev: PointerEvent) => {
      const dx = ev.clientX - startX
      if (which === 'left') {
        const nextLeft = clamp(startLeft + dx, LEFT_MIN, LEFT_MAX)
        const mid = total - nextLeft - widths.value.right
        if (mid < MID_MIN) return
        widths.value = { ...widths.value, left: nextLeft }
      } else {
        const nextRight = clamp(startRight - dx, RIGHT_MIN, RIGHT_MAX)
        const mid = total - widths.value.left - nextRight
        if (mid < MID_MIN) return
        widths.value = { ...widths.value, right: nextRight }
      }
    }
    const onUp = () => {
      dragging.value = null
      persist()
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }

  onMounted(() => {
    applyFit()
    window.addEventListener('resize', applyFit)
  })
  onUnmounted(() => {
    window.removeEventListener('resize', applyFit)
  })

  watch(
    widths,
    () => {
      /* reactive for style binding */
    },
    { deep: true },
  )

  return { widths, dragging, startDrag }
}
