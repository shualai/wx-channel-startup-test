// Local-only error reporting. This never sends data to a remote server.
let pending = false
let windowStart = 0
let reports = 0

async function fetchWithTimeout(url, options = {}) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), 3000)
  try { return await fetch(url, { ...options, signal: controller.signal }) }
  finally { clearTimeout(timer) }
}

export async function reportUIError(error, source = 'ui') {
  const now = Date.now()
  if (now - windowStart > 60000) { windowStart = now; reports = 0 }
  if (pending || reports >= 10) return
  pending = true
  reports++
  try {
    const session = await fetchWithTimeout('/desktop/session').then(r => r.json())
    if (!session.token) return
    await fetchWithTimeout('/desktop/client-error', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Desktop-Token': session.token },
      body: JSON.stringify({ source, message: String(error?.message || error || '未知页面错误').slice(0, 1000), stack: String(error?.stack || '').slice(0, 2000) }),
    })
  } catch { /* A failed reporter must not trigger another error report. */ }
  finally { pending = false }
}
