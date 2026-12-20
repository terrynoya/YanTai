/** Kindle Paperwhite 4：6" / 300 ppi。 */
export const KINDLE_PW4 = {
  id: 'kindle-pw4',
  label: 'Kindle Paperwhite 4',
  width: 1072,
  height: 1448,
  ppi: 300,
} as const

export const READ_PAGE = {
  padX: 48,
  padTop: 40,
  padBottom: 40,
  /** PW4 出厂 Aa 4 @300ppi（约 6pt 物理字号）。 */
  fontSize: 24,
  /** Kindle 行距 Default。 */
  lineHeight: 1.4,
  fontFamily: "'Source Han Serif SC', 'Noto Serif SC', 'Songti SC', 'SimSun', serif",
} as const

/** Kindle Aa 1–8 → 设备像素（300 ppi 1:1）。 */
export const KINDLE_AA_PX = [16, 18, 21, 24, 28, 32, 37, 42] as const

export const KINDLE_LINE = {
  tight: 1.2,
  default: 1.4,
  loose: 1.8,
} as const

export function clampFontSize(px: number) {
  const n = Math.round(Number(px) || READ_PAGE.fontSize)
  return Math.min(42, Math.max(16, n))
}

export function clampLineHeight(lh: number) {
  const n = Number(lh)
  if (!Number.isFinite(n)) return READ_PAGE.lineHeight
  return Math.min(2, Math.max(1.2, Math.round(n * 10) / 10))
}

export function kindleAaIndex(px: number) {
  const size = clampFontSize(px)
  let best = 0
  let dist = Infinity
  KINDLE_AA_PX.forEach((v, i) => {
    const d = Math.abs(v - size)
    if (d < dist) {
      dist = d
      best = i
    }
  })
  return best
}

export type PageSlice = { from: number; to: number; text: string }

export type PageTypeFace = {
  width: number
  fontSize: number
  lineHeight: number | string
  fontFamily: string
  letterSpacing?: string
  wordSpacing?: string
}

export function contentBox(device = KINDLE_PW4) {
  return {
    width: device.width - READ_PAGE.padX * 2,
    height: device.height - READ_PAGE.padTop - READ_PAGE.padBottom,
  }
}

/** 离屏整页：尺寸/页边与可见稿纸相同，避免量到栏宽或丢掉段间距。 */
export function createPageMeasurer() {
  const box = contentBox(KINDLE_PW4)
  const paper = document.createElement('article')
  paper.setAttribute('aria-hidden', 'true')
  paper.dataset.readMeasure = '1'
  paper.style.cssText = [
    'position:fixed',
    'left:-20000px',
    'top:0',
    'visibility:hidden',
    'pointer-events:none',
    'z-index:-1',
    `width:${KINDLE_PW4.width}px`,
    `height:${KINDLE_PW4.height}px`,
    'box-sizing:border-box',
    `padding:${READ_PAGE.padTop}px ${READ_PAGE.padX}px ${READ_PAGE.padBottom}px`,
    'margin:0',
    'overflow:hidden',
  ].join(';')
  const host = document.createElement('p')
  host.style.cssText = [
    'margin:0',
    'padding:0',
    'width:100%',
    'white-space:pre-wrap',
    'overflow-wrap:anywhere',
    'word-break:break-word',
    'height:auto',
    'max-height:none',
  ].join(';')
  paper.appendChild(host)
  document.body.appendChild(paper)

  function apply(face: PageTypeFace) {
    const family = face.fontFamily || READ_PAGE.fontFamily
    const size = typeof face.fontSize === 'number' ? `${face.fontSize}px` : String(face.fontSize)
    paper.style.fontFamily = family
    paper.style.fontSize = size
    host.style.fontFamily = family
    host.style.fontSize = size
    host.style.lineHeight = String(face.lineHeight || READ_PAGE.lineHeight)
    host.style.letterSpacing = face.letterSpacing || 'normal'
    host.style.wordSpacing = face.wordSpacing || 'normal'
  }

  function measure(text: string) {
    host.textContent = text || '\u200b'
    return host.scrollHeight
  }

  function destroy() {
    paper.remove()
  }

  return { apply, measure, destroy, height: box.height, width: box.width }
}

export function paginateBody(
  body: string,
  measureHeight: (text: string) => number,
  maxHeight: number,
): PageSlice[] {
  const runes = Array.from(body || '')
  if (!runes.length) return []
  const n = runes.length
  const pages: PageSlice[] = []
  let start = 0
  while (start < n) {
    const remain = n - start
    let fit = 1
    let probe = 1
    while (probe < remain && measureHeight(runes.slice(start, start + probe).join('')) <= maxHeight) {
      fit = probe
      if (probe === remain) break
      probe = Math.min(remain, probe * 2)
      if (probe === fit) break
    }
    let lo = fit
    let hi = remain
    if (fit < remain && measureHeight(runes.slice(start, start + probe).join('')) > maxHeight) {
      hi = probe
    }
    while (lo + 1 < hi) {
      const mid = (lo + hi) >> 1
      if (measureHeight(runes.slice(start, start + mid).join('')) <= maxHeight) lo = mid
      else hi = mid
    }
    if (measureHeight(runes.slice(start, start + hi).join('')) <= maxHeight) fit = hi
    else fit = lo
    fit = Math.max(1, Math.min(remain, fit))
    const to = start + fit
    pages.push({ from: start, to, text: runes.slice(start, to).join('') })
    start = to
  }
  return pages
}

export function pageIndexForOffset(pages: PageSlice[], offset: number | null | undefined): number {
  if (!pages.length) return 0
  if (offset == null || offset < 0) return 0
  for (let i = 0; i < pages.length; i++) {
    if (offset < pages[i].to) return i
  }
  return pages.length - 1
}

export function splitSentences(text: string): { text: string; from: number; to: number; speak: boolean }[] {
  const runes = Array.from(text || '')
  if (!runes.length) return []
  const out: { text: string; from: number; to: number; speak: boolean }[] = []
  let start = 0
  const ender = /[。！？!?…]/
  for (let i = 0; i < runes.length; i++) {
    const ch = runes[i]
    if (ender.test(ch) || ch === '\n') {
      const to = i + 1
      const slice = runes.slice(start, to).join('')
      if (slice.length) {
        out.push({ text: slice, from: start, to, speak: slice.replace(/\s/g, '').length > 0 })
      }
      start = to
    }
  }
  if (start < runes.length) {
    const tail = runes.slice(start).join('')
    if (tail.length) {
      out.push({ text: tail, from: start, to: runes.length, speak: tail.replace(/\s/g, '').length > 0 })
    }
  }
  if (!out.length && text.length) {
    out.push({ text, from: 0, to: runes.length, speak: text.replace(/\s/g, '').length > 0 })
  }
  return out
}
