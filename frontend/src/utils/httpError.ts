/** Gateways may return an HTML error page, including with a misleading 2xx status. */
export function isHtmlResponse(data: unknown, contentType?: unknown): boolean {
  if (typeof data !== 'string') return false
  if (typeof contentType === 'string' && /\btext\/html\b/i.test(contentType)) return true
  return /^(?:<!--[\s\S]*?-->\s*)*(?:<!doctype\s+html\b|<(?:html|head|body)\b)/i.test(data.trimStart())
}

export function httpErrorMessage(data: unknown, htmlFallback: string): string | undefined {
  let message: unknown
  if (data && typeof data === 'object') {
    const payload = data as { error?: string | { message?: unknown }; message?: unknown }
    message = typeof payload.error === 'string'
      ? payload.error
      : payload.error?.message || payload.message
  } else if (typeof data === 'string') {
    message = data
  }
  if (typeof message !== 'string' || !message.trim()) return undefined
  return isHtmlResponse(message) ? htmlFallback : message
}
