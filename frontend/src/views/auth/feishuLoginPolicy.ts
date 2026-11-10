// The provider's QR iframe returns a temporary code. Match the exact origin;
// suffix/regex matching would also trust lookalike domains.
export function feishuScanTarget(origin: string, data: unknown, authorizationURL: string): string | null {
  if (origin !== 'https://passport.feishu.cn' || !authorizationURL || !data || typeof data !== 'object') return null
  const message = data as { source?: unknown; tmp_code?: unknown }
  if (message.source !== 'qrcode' || typeof message.tmp_code !== 'string' || !message.tmp_code || message.tmp_code.length > 2048) return null
  try {
    const target = new URL(authorizationURL)
    if (target.origin !== 'https://passport.feishu.cn' || target.pathname !== '/suite/passport/oauth/authorize') return null
    target.searchParams.set('tmp_code', message.tmp_code)
    return target.href
  } catch { return null }
}
