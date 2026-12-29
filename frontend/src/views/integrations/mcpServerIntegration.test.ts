import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildClaudeCodeCommand,
  buildCustomerServiceAskPreset,
  buildHttpClientSnippet,
  buildVsCodeClientSnippet,
  buildMcpEndpointUrl,
  buildStdioBridgeSnippet,
  groupTools,
  mcpServerKey,
  MCP_TOKEN_PLACEHOLDER,
} from './mcpServerIntegration'

test('buildMcpEndpointUrl strips the api prefix and joins the endpoint path', () => {
  assert.equal(buildMcpEndpointUrl('https://kb.example.com/api/v1', '/mcp/abc'), 'https://kb.example.com/mcp/abc')
  assert.equal(buildMcpEndpointUrl('https://kb.example.com/api/v1/', 'mcp/abc'), 'https://kb.example.com/mcp/abc')
  assert.equal(buildMcpEndpointUrl('http://localhost:8080', '/mcp/x'), 'http://localhost:8080/mcp/x')
})

test('mcpServerKey slugs the endpoint name', () => {
  assert.equal(mcpServerKey('Docs Bot!'), 'weknora-docs-bot')
  assert.equal(mcpServerKey('  '), 'weknora')
  assert.equal(mcpServerKey('产品知识库'), 'weknora')
  assert.equal(mcpServerKey('产品知识库', '3f9a2c1e-aaaa'), 'weknora-3f9a2c1e')
  assert.notEqual(mcpServerKey('知识库A', 'id-one'), mcpServerKey('知识库B', 'id-two'))
})

test('dedicated MCP origin supplies the displayed URL and every client snippet', () => {
  const url = buildMcpEndpointUrl('https://kb.example.com/api/v1', '/mcp/endpoint-1', ' http://192.0.2.143:8081/ ')
  assert.equal(url, 'http://192.0.2.143:8081/mcp/endpoint-1')
  const http = JSON.parse(buildHttpClientSnippet('Docs', url, 'mcp_fixture')).mcpServers['weknora-docs']
  const vscode = JSON.parse(buildVsCodeClientSnippet('Docs', url, 'mcp_fixture')).servers['weknora-docs']
  const stdio = JSON.parse(buildStdioBridgeSnippet('Docs', url, 'mcp_fixture')).mcpServers['weknora-docs']
  assert.equal(http.url, url)
  assert.equal(vscode.url, url)
  assert.equal(http.headers.Authorization, 'Bearer mcp_fixture')
  assert.equal(vscode.headers.Authorization, 'Bearer mcp_fixture')
  assert.ok(buildClaudeCodeCommand('Docs', url, 'mcp_fixture').includes(url))
  assert.ok(stdio.args.includes(url))
  assert.equal(stdio.env.WEKNORA_MCP_AUTH, 'Bearer mcp_fixture')
})

test('missing or invalid dedicated MCP origins preserve the current API address', () => {
  for (const origin of ['', ' ', '/mcp', 'not-a-url', 'javascript:alert(1)', 'ftp://kb.example.com',
    'https://user:secret@kb.example.com', 'https://kb.example.com/api',
    'https://kb.example.com/?token=fixture', 'https://kb.example.com/#fragment']) {
    assert.equal(buildMcpEndpointUrl('https://kb.example.com/api/v1', '/mcp/abc', origin), 'https://kb.example.com/mcp/abc')
  }
  assert.equal(buildMcpEndpointUrl('http://localhost:8080', 'mcp/abc', 'https://mcp.example.com'), 'https://mcp.example.com/mcp/abc')
})

test('http snippet carries url and bearer header', () => {
  const parsed = JSON.parse(buildHttpClientSnippet('Docs', 'https://h/mcp/1', 'mcp_t'))
  assert.deepEqual(parsed, {
    mcpServers: { 'weknora-docs': { url: 'https://h/mcp/1', headers: { Authorization: 'Bearer mcp_t' } } },
  })
})

test('snippets fall back to a placeholder when no token is known', () => {
  assert.match(buildHttpClientSnippet('a', 'u', ''), new RegExp(MCP_TOKEN_PLACEHOLDER))
  assert.match(buildClaudeCodeCommand('a', 'u', ''), new RegExp(MCP_TOKEN_PLACEHOLDER))
  const bridge = JSON.parse(buildStdioBridgeSnippet('a', 'https://h/mcp/1', ''))
  assert.equal(bridge.mcpServers['weknora-a'].command, 'npx')
  assert.ok(bridge.mcpServers['weknora-a'].args.includes('https://h/mcp/1'))
})

test('claude code command uses the http transport', () => {
  assert.equal(
    buildClaudeCodeCommand('Docs', 'https://h/mcp/1', 'mcp_t'),
    'claude mcp add --transport http weknora-docs https://h/mcp/1 --header "Authorization: Bearer mcp_t"',
  )
})

test('groupTools keeps backend order and drops empty groups', () => {
  const grouped = groupTools(['retrieve', 'chat', 'wiki', 'ingest'], [
    { name: 'ask', group: 'chat', destructive: false },
    { name: 'search_knowledge', group: 'retrieve', destructive: false },
    { name: 'delete_document', group: 'ingest', destructive: true },
  ])
  assert.deepEqual(grouped.map((g) => g.group), ['retrieve', 'chat', 'ingest'])
  assert.deepEqual(grouped[0].tools.map((t) => t.name), ['search_knowledge'])
})


test('stdio fallback pins the bridge and passes the bearer value through its env', () => {
  const token = 'mcp_SYNTHETIC_TOKEN_001'
  const config = JSON.parse(buildStdioBridgeSnippet('Docs', 'https://h/mcp/1', token)).mcpServers['weknora-docs']
  assert.deepEqual(config.args, ['-y', 'mcp-remote@0.15.1', 'https://h/mcp/1', '--header', 'Authorization:${WEKNORA_MCP_AUTH}'])
  assert.deepEqual(config.env, { WEKNORA_MCP_AUTH: `Bearer ${token}` })
  assert.equal(JSON.stringify(config.args).includes(token), false)
})

test('stdio fallback keeps the placeholder in env when the one-time token is unavailable', () => {
  const config = JSON.parse(buildStdioBridgeSnippet('Docs', 'https://h/mcp/1', '')).mcpServers['weknora-docs']
  assert.deepEqual(config.env, { WEKNORA_MCP_AUTH: `Bearer ${MCP_TOKEN_PLACEHOLDER}` })
  assert.equal(config.args.includes('Authorization:${WEKNORA_MCP_AUTH}'), true)
  assert.equal(JSON.stringify(config.args).includes(MCP_TOKEN_PLACEHOLDER), false)
})


test('VS Code snippet is a ready workspace mcp.json with native HTTP and bearer auth', () => {
  const config = JSON.parse(buildVsCodeClientSnippet('Docs', 'https://h/mcp/1', 'mcp_fixture'))
  assert.deepEqual(config, {
    servers: { 'weknora-docs': { type: 'http', url: 'https://h/mcp/1', headers: { Authorization: 'Bearer mcp_fixture' } } },
  })
})

test('VS Code snippet uses the endpoint id and placeholder when name and token are unavailable', () => {
  const config = JSON.parse(buildVsCodeClientSnippet('知识库', 'https://h/mcp/2', '', 'id-two'))
  assert.deepEqual(config, {
    servers: { 'weknora-idtwo': { type: 'http', url: 'https://h/mcp/2', headers: { Authorization: `Bearer ${MCP_TOKEN_PLACEHOLDER}` } } },
  })
})

test('buildCustomerServiceAskPreset configures human-like tone, 5-200 char bounds, and plain text mode', () => {
  const preset = buildCustomerServiceAskPreset()
  assert.equal(preset.ask_min_chars, 5)
  assert.equal(preset.ask_max_chars, 200)
  assert.equal(preset.ask_plain_text, true)
  assert.ok(preset.ask_system_prompt.includes('真人客服'))
  assert.ok(preset.ask_system_prompt.trim().length > 20)
})
