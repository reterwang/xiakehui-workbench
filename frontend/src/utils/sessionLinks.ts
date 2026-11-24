export interface ConversationLink {
  kind: 'private' | 'share'
  id: string
}

const conversationPath = /^\/(platform\/chat|share\/chat)\/([0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12})$/i
const pendingPathKey = 'weknora_pending_conversation_path'

export function parseConversationLinks(text: string, origin: string): ConversationLink[] {
  const links: ConversationLink[] = []
  const seen = new Set<string>()
  for (const candidate of text.matchAll(/https?:\/\/[^\s<>"'`()\[\]，。；、！？）］」】》]+/gi)) {
    const entry = candidate[0].replace(/[.,;!?]+$/, '')
    try {
      const url = new URL(entry)
      const match = url.pathname.match(conversationPath)
      if (url.origin !== origin || url.username || url.password || !match) continue
      const kind = match[1].toLowerCase() === 'share/chat' ? 'share' : 'private'
      const id = match[2].toLowerCase()
      const key = `${kind}:${id}`
      if (seen.has(key)) continue
      seen.add(key)
      links.push({ kind, id })
      if (links.length === 3) break
    } catch {
      continue
    }
  }
  return links
}

export function isConversationPath(path: string): boolean {
  return conversationPath.test(path)
}

export function rememberConversationPath(path: string): void {
  if (isConversationPath(path)) sessionStorage.setItem(pendingPathKey, path)
}

export function consumeConversationPath(): string | undefined {
  const path = sessionStorage.getItem(pendingPathKey)
  sessionStorage.removeItem(pendingPathKey)
  return path && isConversationPath(path) ? path : undefined
}
