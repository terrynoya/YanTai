const KEY = 'ne.lastWorkId'

export function rememberWork(id: string) {
  if (id) localStorage.setItem(KEY, id)
}

export function lastWorkId() {
  return localStorage.getItem(KEY) || ''
}
