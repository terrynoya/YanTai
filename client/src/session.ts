let leaseId = ''
let workId = ''
let timer: number | null = null
let stolenHandler: ((msg: string) => void) | null = null

export function getLeaseId() {
  return leaseId
}

export function onLeaseStolen(fn: (msg: string) => void) {
  stolenHandler = fn
}

export function noteLeaseError(code: string, message: string) {
  if (code === 'LEASE_EXPIRED' || code === 'LEASE_TAKEN') {
    stolenHandler?.(message)
  }
}

export async function acquireLease(id: string, force = true) {
  const { api } = await import('./api')
  const res = await api.post<{ leaseId: string; stolen?: boolean }>(`/api/v1/works/${id}/lease`, {
    leaseId: workId === id ? leaseId : '',
    force,
  })
  leaseId = res.leaseId
  workId = id
  return res
}

export function startLeaseHeartbeat(id: string) {
  stopLeaseHeartbeat()
  timer = window.setInterval(() => {
    void acquireLease(id, false).catch((e) => {
      noteLeaseError(e.code, e.message)
    })
  }, 45000)
}

export function stopLeaseHeartbeat() {
  if (timer) {
    window.clearInterval(timer)
    timer = null
  }
}
