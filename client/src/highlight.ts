export type Seg = { text: string; hit: boolean }

export function splitHits(body: string, labels: string[]): Seg[] {
  const names = [...new Set(labels.filter(Boolean))].sort((a, b) => b.length - a.length)
  if (!body) return []
  if (!names.length) return [{ text: body, hit: false }]
  const segs: Seg[] = []
  let rest = body
  while (rest) {
    let best = -1
    let which = ''
    for (const n of names) {
      const i = rest.indexOf(n)
      if (i < 0) continue
      if (best < 0 || i < best || (i === best && n.length > which.length)) {
        best = i
        which = n
      }
    }
    if (best < 0) {
      segs.push({ text: rest, hit: false })
      break
    }
    if (best > 0) segs.push({ text: rest.slice(0, best), hit: false })
    segs.push({ text: which, hit: true })
    rest = rest.slice(best + which.length)
  }
  return segs
}
