export interface ProductionLibraryListState {
  scrollTop: number
}

export interface ProductionLibraryDetailState {
  search: string
  status: string
  sort: string
  selected: string[]
  scrollTop: number
}

const listStates = new Map<string, ProductionLibraryListState>()
const detailStates = new Map<string, ProductionLibraryDetailState>()
let flash = ''

function scopeKey(tenantId: string | number | null | undefined) {
  return tenantId ? String(tenantId) : 'anonymous'
}

export function libraryListState(tenantId: string | number | null | undefined): ProductionLibraryListState {
  const key = scopeKey(tenantId)
  let state = listStates.get(key)
  if (!state) {
    state = { scrollTop: 0 }
    listStates.set(key, state)
  }
  return state
}

export function libraryDetailState(tenantId: string | number | null | undefined, libraryId: string): ProductionLibraryDetailState {
  const key = `${scopeKey(tenantId)}:${libraryId}`
  let state = detailStates.get(key)
  if (!state) {
    state = { search: '', status: '', sort: 'newest', selected: [], scrollTop: 0 }
    detailStates.set(key, state)
  }
  return state
}

export function setProductionFlash(message: string) {
  flash = message
}

export function takeProductionFlash() {
  const message = flash
  flash = ''
  return message
}
