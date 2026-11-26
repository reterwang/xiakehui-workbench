export const ZLOOP_IMPORT_LIMIT = 10
const dayMilliseconds = 86_400_000

export function zloopHistoryWindow(range: '7' | '30' | 'custom', from: string, to: string, now = new Date()) {
  const datePattern = /^\d{4}-\d{2}-\d{2}$/
  if (range === 'custom' && (!datePattern.test(from) || !datePattern.test(to))) return null
  const start = range === 'custom' ? new Date(`${from}T00:00:00`) : new Date(now)
  const end = range === 'custom' ? new Date(`${to}T00:00:00`) : new Date(now)
  if (range !== 'custom') {
    start.setHours(0, 0, 0, 0)
    end.setHours(0, 0, 0, 0)
    start.setDate(start.getDate() - Number(range) + 1)
  }
  end.setDate(end.getDate() + 1)
  const duration = end.getTime() - start.getTime()
  if (!(duration > 0 && duration <= 90 * dayMilliseconds)) return null
  return { from: start.toISOString(), to: end.toISOString() }
}
