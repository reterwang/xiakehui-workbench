export const REQUIRE_SCAN_KEY = 'weknora_require_scan'
export const SSO_ATTEMPT_KEY = 'weknora_sso_attempt'

interface CompanySignInDependencies {
  config(): Promise<{ enabled: boolean; login_url?: string }>
  restore(): Promise<boolean>
  exchange(): Promise<{ status: number; ok: boolean; json(): Promise<any> }>
  accept(response: any): Promise<void>
  enter(): void
  password(): void
  redirect(url: string): void
  local: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
  session: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
  origin: string
  state: string | null
  nonce(): string
  now(): number
}

// Normal entry may reuse the corporate session. Explicit logout always opens
// the gateway's QR page before exchanging another platform session.
export async function companySignIn(d: CompanySignInDependencies, scanAgain = false) {
  const config = await d.config()
  if (!config.enabled) return d.password()
  if (!scanAgain && await d.restore()) return d.enter()

  const openScanner = () => {
    if (!config.login_url) throw new Error('公司扫码登录地址未配置')
    const state = d.nonce()
    d.local.setItem(REQUIRE_SCAN_KEY, 'true')
    d.session.setItem(SSO_ATTEMPT_KEY, JSON.stringify({ state, at: d.now() }))
    const url = new URL(config.login_url)
    url.searchParams.set('urlParam', `/redirect?redirect=${d.origin}%2Fsso%3Fstate%3D${encodeURIComponent(state)}`)
    d.redirect(url.toString())
  }

  let callback = false
  if (d.state) {
    let attempt: { state: string; at: number } | null = null
    try { attempt = JSON.parse(d.session.getItem(SSO_ATTEMPT_KEY) || 'null') } catch { /* retry below */ }
    if (!attempt || attempt.state !== d.state || d.now() - attempt.at > 10 * 60_000 || d.now() < attempt.at) {
      throw new Error('扫码登录已过期，请重新扫码')
    }
    callback = true
  }
  if (scanAgain || (!callback && d.local.getItem(REQUIRE_SCAN_KEY) === 'true')) return openScanner()

  const result = await d.exchange()
  if (result.status === 401) {
    if (callback) throw new Error('公司认证未完成，请重新扫码')
    return openScanner()
  }
  const response = await result.json()
  if (!result.ok || !response.success) throw new Error(response.message || '公司登录失败，请重试')
  await d.accept(response)
  d.local.removeItem(REQUIRE_SCAN_KEY)
  d.session.removeItem(SSO_ATTEMPT_KEY)
  d.enter()
}
