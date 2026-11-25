// The provider's QR iframe returns a temporary code. Match the exact origin;
// suffix/regex matching would also trust lookalike domains.
const feishuOrigin = 'https://passport.feishu.cn'

export function feishuQRCodeURLs(authorizationURL: string, qrURL: string): { authorizationURL: string; qrURL: string } | null {
  try {
    const auth = new URL(authorizationURL)
    const qr = new URL(qrURL)
    if (auth.origin !== feishuOrigin || auth.pathname !== '/suite/passport/oauth/authorize' || auth.username || auth.password) return null
    if (qr.origin !== feishuOrigin || qr.pathname !== '/suite/passport/sso/qr' || qr.username || qr.password) return null
    if (qr.searchParams.get('goto') !== auth.href || !auth.searchParams.get('state') || !auth.searchParams.get('client_id') || auth.searchParams.get('response_type') !== 'code') return null
    return { authorizationURL: auth.href, qrURL: qr.href }
  } catch { return null }
}

export function feishuScanTarget(origin: string, data: unknown, authorizationURL: string): string | null {
  if (origin !== feishuOrigin || !authorizationURL || !data || typeof data !== 'object') return null
  const message = data as { source?: unknown; tmp_code?: unknown }
  if (message.source !== 'qrcode' || typeof message.tmp_code !== 'string' || !message.tmp_code || message.tmp_code.length > 2048) return null
  try {
    const target = new URL(authorizationURL)
    if (target.origin !== feishuOrigin || target.pathname !== '/suite/passport/oauth/authorize' || target.username || target.password) return null
    target.searchParams.set('tmp_code', message.tmp_code)
    return target.href
  } catch { return null }
}
