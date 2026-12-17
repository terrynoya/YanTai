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
  padBottom: 56,
  fontSize: 22,
  lineHeight: 1.8,
  fontFamily: "'Source Han Serif SC', 'Noto Serif SC', 'Songti SC', 'SimSun', serif",
} as const

export type PageSlice = { from: number; to: number; text: string }

export function contentBox(device = KINDLE_PW4) {
  return {
    width: device.width - READ_PAGE.padX * 2,
    height: device.height - READ_PAGE.padTop - READ_PAGE.padBottom,
  }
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

export function splitSentences(text: string): { text: string; from: number; to: number }[] {
  const runes = Array.from(text || '')
  if (!runes.length) return []
  const out: { text: string; from: number; to: number }[] = []
  let start = 0
  const ender = /[。！？!?…]/
  for (let i = 0; i < runes.length; i++) {
    const ch = runes[i]
    if (ender.test(ch) || ch === '\n') {
      const to = i + 1
      const slice = runes.slice(start, to).join('')
      if (slice.replace(/\s/g, '').length) out.push({ text: slice, from: start, to })
      start = to
    }
  }
  if (start < runes.length) {
    const tail = runes.slice(start).join('')
    if (tail.replace(/\s/g, '').length) out.push({ text: tail, from: start, to: runes.length })
  }
  if (!out.length && text.replace(/\s/g, '').length) {
    out.push({ text, from: 0, to: runes.length })
  }
  return out
}
