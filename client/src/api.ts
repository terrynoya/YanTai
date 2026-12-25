import { getLeaseId, noteLeaseError } from './session'

const token = (import.meta.env.VITE_DEV_TOKEN as string | undefined) || ''

export class ApiError extends Error {
  code: string
  status: number
  body: any
  constructor(message: string, code: string, status: number, body?: any) {
    super(message)
    this.code = code
    this.status = status
    this.body = body ?? null
  }
}

function headers(json = true): HeadersInit {
  const h: Record<string, string> = {}
  if (json) h['Content-Type'] = 'application/json'
  if (token) h.Authorization = `Bearer ${token}`
  const lease = getLeaseId()
  if (lease) h['X-Lease-Id'] = lease
  return h
}

async function parse<T>(res: Response): Promise<T> {
  const text = await res.text()
  let data: any = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      if (!res.ok) {
        const message = text.trim().slice(0, 120) || `请求失败 ${res.status}`
        noteLeaseError('HTTP', message)
        throw new ApiError(message, 'HTTP', res.status, { raw: text })
      }
      throw new ApiError(`响应不是 JSON（HTTP ${res.status}）`, 'HTTP', res.status, { raw: text })
    }
  }
  if (!res.ok) {
    const err = data?.error
    const code = (typeof err === 'object' && err?.code) || 'HTTP'
    const message =
      (typeof err === 'object' && err?.message) ||
      (typeof err === 'string' ? err : '') ||
      `请求失败 ${res.status}`
    noteLeaseError(code, message)
    throw new ApiError(message, code, res.status, data)
  }
  return data as T
}

export const api = {
  get: <T>(path: string, signal?: AbortSignal) => fetch(path, { headers: headers(false), signal }).then(parse<T>),
  post: <T>(path: string, body?: unknown) =>
    fetch(path, { method: 'POST', headers: headers(), body: body ? JSON.stringify(body) : undefined }).then(parse<T>),
  put: <T>(path: string, body?: unknown) =>
    fetch(path, { method: 'PUT', headers: headers(), body: body ? JSON.stringify(body) : undefined }).then(parse<T>),
  delete: <T>(path: string) => fetch(path, { method: 'DELETE', headers: headers(false) }).then(parse<T>),
}

export type TtsVoice = { id: string; label: string; hint?: string }
export type TtsMeta = {
  enabled: boolean
  provider: string
  defaultVoice: string
  maxRunes: number
  voices: TtsVoice[]
}

export async function fetchTtsSpeak(
  body: { text: string; voice: string; rateSlider: number },
  signal?: AbortSignal,
): Promise<Blob> {
  const res = await fetch('/api/v1/tts/speak', {
    method: 'POST',
    headers: headers(),
    body: JSON.stringify(body),
    signal,
  })
  if (!res.ok) {
    const text = await res.text()
    let data: any = null
    try {
      data = text ? JSON.parse(text) : null
    } catch {
      data = { raw: text }
    }
    const err = data?.error
    const code = (typeof err === 'object' && err?.code) || 'HTTP'
    const message =
      (typeof err === 'object' && err?.message) ||
      (typeof err === 'string' ? err : '') ||
      `朗读失败 ${res.status}`
    noteLeaseError(code, message)
    throw new ApiError(message, code, res.status, data)
  }
  return res.blob()
}

export type Work = {
  id: string
  title: string
  genre: string
  audience?: string
  language?: string
  pov?: string
  chapterCount?: number
  targetWords?: number
  wordsPerChapterOverride?: number
  wordsPerChapterLocked?: boolean
  styleGuide?: string
  themeOneLiner?: string
  createdAt: string
  updatedAt: string
}
export type Page = { id: string; workId: string; title: string; kind: string; sort: number; canvasJson: string }
export type Chapter = {
  id: string
  workId: string
  idx: number
  title: string
  status: string
  body: string
  source?: string
  needsSplit?: boolean
  summary?: string
  postprocess?: string
  confirmedAt?: string
}
export type Character = {
  id: string
  workId: string
  name: string
  role: string
  bio: string
  frozenJson: string
  portraitHint: string
  source?: string
  status?: string
  needsReview?: boolean
  aliasesJson?: string
}
export type DiffSpan = { kind: 'equal' | 'add' | 'del'; text: string }
export type ChapterVersion = {
  id: string
  chapterId: string
  title: string
  source: string
  createdAt: string
  chars?: number
  body?: string
}
export type RelationStage = { id: string; chapterId: string; fromChapter: number; value: string; note?: string }
export type Relation = { stages?: RelationStage[]; id: string; workId: string; fromId: string; toId: string; kind: string; note: string }
export type ImportJob = {
  id: string
  status: string
  step: string
  doneParts: number
  totalParts: number
  nameCount: number
  heuristic: boolean
  note: string
  error?: string
}
export type WorkBundle = Work & {
  wordsPerChapter?: number
  pages: Page[]
  chapters: Chapter[]
  characters: Character[]
  relations: Relation[]
  wordCount: number
  reviewPending?: number
  appearances?: Appearance[]
  importJob?: ImportJob
  locations?: { id: string; name: string }[]
  events?: {
    id: string
    chapterId: string
    idx: number
    title: string
    summary: string
    locationId: string
    place: string
    source?: string
  }[]
}
export type ThreadPoint = { chapterId: string; eventId?: string; note?: string; kind: 'plant'|'mention'|'resolve'; inactive?: boolean }
export type StoryThread = {
  version: number
  plantId?: string
  dueId?: string
  points?: ThreadPoint[]
  id: string
  title: string
  plantedChapter: number
  dueChapter: number
  status: string
}
export type Appearance = {
  characterId: string
  chapterId: string
  idx: number
  title: string
  count: number
  offset: number
}
export type CanvasDoc = {
  nodes: { id: string; entityId: string; kind: string; x: number; y: number }[]
  edges: { id: string; relationId: string; source: string; target: string }[]
  viewport?: unknown
}
export type AgentThread = { id: string; workId: string; chapterId: string }

export async function readSSE(
  path: string,
  body: unknown,
  onEvent: (event: string, data: any) => void,
  signal?: AbortSignal,
) {
  const res = await fetch(path, {
    method: 'POST',
    headers: headers(),
    body: JSON.stringify(body),
    signal,
  })
  if (!res.ok || !res.body) {
    await parse(res)
    return
  }
  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buf = ''
  let event = 'message'
  while (true) {
    const { done, value } = await reader.read()
    if (done) break
    buf += decoder.decode(value, { stream: true })
    const parts = buf.split('\n')
    buf = parts.pop() || ''
    for (const line of parts) {
      if (line.startsWith('event:')) {
        event = line.slice(6).trim()
      } else if (line.startsWith('data:')) {
        const raw = line.slice(5).trim()
        let data: any = raw
        try {
          data = JSON.parse(raw)
        } catch {
          /* keep string */
        }
        onEvent(event, data)
        event = 'message'
      } else if (line.trim() === '') {
        event = 'message'
      }
    }
  }
}
