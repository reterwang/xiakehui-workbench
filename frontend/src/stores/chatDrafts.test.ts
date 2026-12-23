import test from 'node:test'
import assert from 'node:assert/strict'
import { describe, it } from 'node:test'

const storage = new Map<string, unknown>()

class Transaction {
  private readonly writes: Array<{ key: IDBValidKey; value: unknown }> = []
  readonly mode: IDBTransactionMode
  error: DOMException | null = null
  oncomplete: (() => void) | null = null
  onabort: (() => void) | null = null
  readonly store = {
    get: (key: IDBValidKey) => {
      const request = { result: storage.get(String(key)), onsuccess: null as (() => void) | null, onerror: null }
      queueMicrotask(() => request.onsuccess?.())
      return request
    },
    put: (value: unknown, key: IDBValidKey) => { this.writes.push({ key, value }) },
    delete: (key: IDBValidKey) => { this.writes.push({ key, value: undefined }) },
  }

  constructor(mode: IDBTransactionMode) { this.mode = mode }

  objectStore() { return this.store }

  commit(target: Map<string, unknown>) {
    for (const write of this.writes) {
      if (write.value === undefined) target.delete(String(write.key))
      else target.set(String(write.key), write.value)
    }
  }
}

const previousIndexedDB = globalThis.indexedDB

function installDatabaseMock() {
  const request = {
    result: {
      onversionchange: null as (() => void) | null,
      close() {},
      transaction: (_name: string, mode: IDBTransactionMode) => {
        const tx = new Transaction(mode)
        setTimeout(() => {
          tx.commit(storage)
          tx.oncomplete?.()
        })
        return tx
      },
    },
    onupgradeneeded: null as (() => void) | null,
    onsuccess: null as (() => void) | null,
    onerror: null as (() => void) | null,
    onblocked: null as (() => void) | null,
  }
  Object.defineProperty(globalThis, 'indexedDB', {
    configurable: true,
    value: { open: () => { queueMicrotask(() => request.onsuccess?.()); return request } },
  })
}

describe('chat drafts', { concurrency: false }, () => {
it('isolates browser file drafts by user, workspace, and session', async () => {
  storage.clear()
  installDatabaseMock()
  const drafts = await import('./chatDrafts.ts')
  const userA = drafts.chatDraftKey('user-a', 1, 'session-a')
  const otherSession = drafts.chatDraftKey('user-a', 1, 'session-b')
  const otherWorkspace = drafts.chatDraftKey('user-a', 2, 'session-a')
  const file = new File(['local image bytes'], 'image.png', { type: 'image/png' })
  const draft = { revision: 'revision-a', text: 'draft', images: [file], attachments: [file], mentions: [] }

  await drafts.writeChatDraft(userA, draft)

  const restored = await drafts.readChatDraft(userA)
  assert.equal(restored?.text, 'draft')
  assert.deepEqual(await drafts.readChatDraft(otherSession), undefined)
  assert.deepEqual(await drafts.readChatDraft(otherWorkspace), undefined)
  assert.equal(await restored?.images[0].text(), 'local image bytes')
  assert.equal(await restored?.attachments[0].text(), 'local image bytes')
  Object.defineProperty(globalThis, 'indexedDB', { configurable: true, value: previousIndexedDB })
})

it('removes a matching draft after a newly created session accepts its first message', async () => {
  storage.clear()
  installDatabaseMock()
  const drafts = await import('./chatDrafts.ts')
  const source = drafts.chatDraftKey('user-c', 1)
  const target = drafts.chatDraftKey('user-c', 1, 'session-new')
  const draft = { revision: 'first-send', text: 'new-session prompt', images: [], attachments: [], mentions: [] }

  await drafts.writeChatDraft(source, draft)
  await drafts.writeChatDraft(target, draft)
  await drafts.writeChatDraft(target, undefined, draft.revision)
  await drafts.writeChatDraft(source, undefined, draft.revision)

  assert.deepEqual(await drafts.readChatDraft(source), undefined)
  assert.deepEqual(await drafts.readChatDraft(target), undefined)
  Object.defineProperty(globalThis, 'indexedDB', { configurable: true, value: previousIndexedDB })
})
})
