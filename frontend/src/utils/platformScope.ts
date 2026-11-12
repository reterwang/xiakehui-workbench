/** Only the dedicated admin page/detail route opts into target-tenant APIs.
 * Never changes the authenticated active tenant or rewrites chat/runtime APIs.
 */
export function platformScopedURL(url: string, pageURL: string): string {
  const page = new URL(pageURL)
  const detail = page.pathname.match(/^\/platform\/manage\/tenants\/(\d+)\/knowledge-bases\//)
  const target = detail?.[1] || (page.pathname === '/platform/settings' && page.searchParams.get('section') === 'platform-management'
    ? page.searchParams.get('target_tenant') : null)
  if (!target || !/^[1-9]\d*$/.test(target)) return url
  const prefix = `/api/v1/system/admin/platform/tenants/${target}`
  const member = url.match(/^\/api\/v1\/tenants\/[^/]+\/(members|invitations)(.*)$/)
  if (member) return `${prefix}/${member[1]}${member[2]}`
  if (/^\/api\/v1\/(knowledge-bases|knowledgebase|knowledge|chunks|agents|tags)(\/|\?|$)/.test(url)
    || /^\/api\/v1\/initialization\/(config|initialize)\//.test(url)) {
    return url.replace('/api/v1', prefix)
  }
  return url
}
