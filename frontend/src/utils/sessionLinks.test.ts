import assert from 'node:assert/strict'
import { test } from 'node:test'
import { consumeConversationPath, isConversationPath, parseConversationLinks, rememberConversationPath } from './sessionLinks'

const origin = 'https://example.test'
const sessionId = '69f24445-4f1d-4cbc-9a38-4d744b48c9ad'
const shareId = '4a50ab19-1154-4a70-a0a2-68fd0230fb53'
const privatePath = `/platform/chat/${sessionId}`
const sharePath = `/share/chat/${shareId}`

test('extracts distinct local links from ordinary text while preserving order', () => {
  const text = `先看 [原会话](${origin}${privatePath})，再看分享（${origin}${sharePath}）。重复 ${origin}${privatePath}?ignored=1。`
  assert.deepEqual(parseConversationLinks(text, origin), [
    { kind: 'private', id: sessionId }, { kind: 'share', id: shareId },
  ])
})

test('ignores non-local origins, invalid paths and credential-bearing URLs', () => {
  const candidates = [
    `https://outside.test${sharePath}`,
    `http://example.test${privatePath}`,
    `https://example.test.outside.test${privatePath}`,
    `https://user@example.test${sharePath}`,
    `${origin}${sharePath}/messages`,
    `${origin}/share/chat/bad-id`,
    privatePath,
  ]
  assert.deepEqual(parseConversationLinks(candidates.join(' '), origin), [])
})

test('limits extraction to the first three unique references', () => {
  const ids = Array.from({ length: 4 }, (_, index) => `${sessionId.slice(0, -1)}${index}`)
  assert.deepEqual(parseConversationLinks(ids.map((id) => `${origin}/share/chat/${id}`).join(' '), origin),
    ids.slice(0, 3).map((id) => ({ kind: 'share', id })))
})

test('login return is same-tab, one-time and only accepts conversation paths', () => {
  const values = new Map<string, string>()
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, value: {
    setItem: (key: string, value: string) => values.set(key, value),
    getItem: (key: string) => values.get(key),
    removeItem: (key: string) => values.delete(key),
  } })
  try {
    rememberConversationPath(sharePath)
    rememberConversationPath('//outside.test')
    assert.equal(consumeConversationPath(), sharePath)
    assert.equal(consumeConversationPath(), undefined)
    assert.equal(isConversationPath(privatePath), true)
    assert.equal(isConversationPath('/platform/settings'), false)
  } finally {
    if (descriptor) Object.defineProperty(globalThis, 'sessionStorage', descriptor)
    else Reflect.deleteProperty(globalThis, 'sessionStorage')
  }
})
