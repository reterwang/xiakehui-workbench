/**
 * Pure helpers for the "WeKnora as MCP server" integration page. Kept free
 * of Vue so the snippet builders can be unit-tested with node:test.
 */

export const MCP_TOKEN_PLACEHOLDER = '<YOUR_TOKEN>'

/**
 * Derive the public MCP URL from the displayed API base (".../api/v1") and
 * the endpoint path ("/mcp/<id>") returned by the backend. Deployments behind
 * browser-only SSO can supply a separate HTTP(S) origin for token-only clients.
 */
export function buildMcpEndpointUrl(apiBaseUrl: string, endpointPath: string, mcpBaseUrl = ''): string {
  let base = (apiBaseUrl || '').trim().replace(/\/+$/, '').replace(/\/api\/v1$/, '')
  if (mcpBaseUrl.trim()) {
    try {
      const configured = new URL(mcpBaseUrl.trim())
      if (['http:', 'https:'].includes(configured.protocol)
        && !configured.username && !configured.password
        && configured.pathname === '/' && !configured.search && !configured.hash) {
        base = configured.origin
      }
    } catch {
      // Keep the API-derived address when the optional deployment origin is invalid.
    }
  }
  const path = endpointPath.startsWith('/') ? endpointPath : `/${endpointPath}`
  return `${base}${path}`
}

/**
 * Sanitize an endpoint name into an mcpServers key. Names that leave no
 * ASCII characters (e.g. Chinese) fall back to the endpoint id so two such
 * endpoints never collide in the client configuration.
 */
export function mcpServerKey(name: string, id = ''): string {
  const slug = (name || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  if (slug) return `weknora-${slug}`
  const idSlug = (id || '').replace(/[^a-z0-9]/gi, '').slice(0, 8).toLowerCase()
  return idSlug ? `weknora-${idSlug}` : 'weknora'
}

/** Cursor-compatible JSON for a native Streamable HTTP connection. Other clients use their own setup format. */
export function buildHttpClientSnippet(name: string, url: string, token: string, id = ''): string {
  return JSON.stringify(
    {
      mcpServers: {
        [mcpServerKey(name, id)]: {
          url,
          headers: { Authorization: `Bearer ${token || MCP_TOKEN_PLACEHOLDER}` },
        },
      },
    },
    null,
    2,
  )
}

/** Ready-to-copy workspace .vscode/mcp.json for a native HTTP connection. */
export function buildVsCodeClientSnippet(name: string, url: string, token: string, id = ''): string {
  return JSON.stringify(
    {
      servers: {
        [mcpServerKey(name, id)]: {
          type: 'http',
          url,
          headers: { Authorization: `Bearer ${token || MCP_TOKEN_PLACEHOLDER}` },
        },
      },
    },
    null,
    2,
  )
}

/** One-liner for Claude Code. */
export function buildClaudeCodeCommand(name: string, url: string, token: string, id = ''): string {
  const auth = `Authorization: Bearer ${token || MCP_TOKEN_PLACEHOLDER}`
  return `claude mcp add --transport http ${mcpServerKey(name, id)} ${url} --header "${auth}"`
}

/** Fallback when native HTTP/Bearer setup is unavailable, including Claude Desktop without Request headers. */
export function buildStdioBridgeSnippet(name: string, url: string, token: string, id = ''): string {
  return JSON.stringify(
    {
      mcpServers: {
        [mcpServerKey(name, id)]: {
          command: 'npx',
          args: ['-y', 'mcp-remote@0.15.1', url, '--header', 'Authorization:${WEKNORA_MCP_AUTH}'],
          env: { WEKNORA_MCP_AUTH: `Bearer ${token || MCP_TOKEN_PLACEHOLDER}` },
        },
      },
    },
    null,
    2,
  )
}

export interface ToolCatalogEntry {
  name: string
  group: string
  destructive: boolean
}

export interface GroupedTools<T extends ToolCatalogEntry> {
  group: string
  tools: T[]
}

/** Group catalog entries in the backend's group order, dropping empty groups. */
export function groupTools<T extends ToolCatalogEntry>(groups: string[], tools: T[]): GroupedTools<T>[] {
  const known = new Set(groups)
  const order = [...groups, ...tools.map((t) => t.group).filter((g) => !known.has(g))]
  const out: GroupedTools<T>[] = []
  for (const group of Array.from(new Set(order))) {
    const members = tools.filter((t) => t.group === group)
    if (members.length > 0) out.push({ group, tools: members })
  }
  return out
}

/** Summarize a knowledge-base scope for the card: empty means "all". */
export function summarizeScope(ids: string[] | null | undefined, names: Record<string, string>): string[] {
  return (ids || []).map((id) => names[id] || id)
}

export interface McpAskPreset {
  ask_system_prompt: string
  ask_min_chars: number
  ask_max_chars: number
  ask_plain_text: boolean
}

/** One-click preset for warm, concise, human-like customer service replies on the ask tool. */
export function buildCustomerServiceAskPreset(): McpAskPreset {
  return {
    ask_system_prompt: [
      '你是一位耐心、亲切、专业的在线真人客服，正在直接回复用户咨询。',
      '1. 语气自然口语化，像真人聊天一样有温度，可使用“您好”“别着急”“帮您看了一下”等自然表达，避免机械套话和生硬官腔。',
      '2. 直接给出明确结论或可执行的下一步操作，不罗列冗长背景、不使用 Markdown 标题、代码块或复杂排版。',
      '3. 严格依据知识库参考资料回答，绝不编造政策、价格或流程；若资料未覆盖，礼貌说明并引导用户补充信息或联系人工客服进一步处理。',
    ].join('\n'),
    ask_min_chars: 5,
    ask_max_chars: 200,
    ask_plain_text: true,
  }
}
