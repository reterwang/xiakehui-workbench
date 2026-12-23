import type { MentionItem } from '@/types/mention'

export interface ChatDraft {
  revision: string
  text: string
  images: File[]
  attachments: File[]
  mentions: MentionItem[]
}

export function chatDraftKey(user: string | null, workspace: number | null, session?: string) {
  return user && workspace ? JSON.stringify([user, workspace, session ?? null]) : ''
}

export function newDraftRevision() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('')
}

const storeName = 'drafts'
let database: Promise<IDBDatabase> | undefined
let databaseFactory: IDBFactory | undefined
// Pending writes are visible immediately to a composer mounted in the same tab.
// If browser storage fails, the value stays available until the page closes.
const pending = new Map<string, { draft?: ChatDraft }>()

function openDatabase() {
  if (databaseFactory !== indexedDB) {
    database = undefined
    databaseFactory = indexedDB
  }
  database ??= new Promise((resolve, reject) => {
    const request = indexedDB.open('weknora-chat-drafts', 1)
    request.onupgradeneeded = () => request.result.createObjectStore(storeName)
    request.onsuccess = () => {
      request.result.onversionchange = () => {
        request.result.close()
        database = undefined
        databaseFactory = undefined
      }
      resolve(request.result)
    }
    request.onerror = () => reject(request.error)
    request.onblocked = () => reject(new Error('Chat draft database is blocked'))
  })
  return database
}

export async function readChatDraft(key: string): Promise<ChatDraft | undefined> {
  const current = pending.get(key)
  if (current) return current.draft
  const db = await openDatabase()
  return new Promise((resolve, reject) => {
    const request = db.transaction(storeName).objectStore(storeName).get(key)
    request.onsuccess = () => resolve(pending.has(key) ? pending.get(key)?.draft : request.result)
    request.onerror = () => reject(request.error)
  })
}

export async function writeChatDraft(key: string, draft?: ChatDraft, acceptedRevision?: string) {
  const previous = pending.get(key)
  if (acceptedRevision && previous && previous.draft?.revision !== acceptedRevision) return
  const entry = { draft }
  if (!acceptedRevision || previous) pending.set(key, entry)
  const db = await openDatabase()
  await new Promise<void>((resolve, reject) => {
    const tx = db.transaction(storeName, 'readwrite')
    const store = tx.objectStore(storeName)
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error)
    if (draft) {
      store.put(draft, key)
    } else if (acceptedRevision) {
      const request = store.get(key)
      request.onsuccess = () => {
        if (request.result?.revision === acceptedRevision) store.delete(key)
      }
    } else {
      store.delete(key)
    }
  })
  if (pending.get(key) === entry) pending.delete(key)
}
