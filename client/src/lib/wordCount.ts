/** 中文正文计字：按 Unicode 码点计，不计空白（空格、换行、制表）。标点计入。 */
export function countWords(text: string): number {
  let n = 0
  for (const ch of text || '') {
    if (!/\s/u.test(ch)) n += 1
  }
  return n
}

export function formatCount(n: number): string {
  return n.toLocaleString('zh-CN')
}
