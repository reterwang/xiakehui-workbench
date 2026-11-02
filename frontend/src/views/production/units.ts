import type { ProductionBlock, ProductionUnit } from '@/api/production'

export function unitText(unit: ProductionUnit, blocks: ProductionBlock[]): string {
  return blocks.slice(unit.start_block - 1, unit.end_block).map(block => block.text).join('')
}
export function mergeUnits(units: ProductionUnit[], index: number): ProductionUnit[] {
  const result: ProductionUnit[] = JSON.parse(JSON.stringify(units))
  const current = result[index], next = result[index + 1]
  if (!current || !next || current.end_block + 1 !== next.start_block) return result
  current.end_block = next.end_block
  current.tags = [...new Set([...current.tags, ...next.tags])]
  current.candidates = [...current.candidates, ...next.candidates]
  result.splice(index + 1, 1)
  return result
}
export function splitUnit(units: ProductionUnit[], index: number, afterBlock: number): ProductionUnit[] {
  const result: ProductionUnit[] = JSON.parse(JSON.stringify(units))
  const current = result[index]
  if (!current || afterBlock < current.start_block || afterBlock >= current.end_block) return result
  const right = { ...structuredClone(current), id: `${current.id}:split`, start_block: afterBlock + 1 }
  current.end_block = afterBlock
  result.splice(index + 1, 0, right)
  return result
}
export function downloadText(name: string, text: string, type: string): void {
  const url = URL.createObjectURL(new Blob([text], { type }))
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = name.replace(/[<>:"/\\|?*\x00-\x1f]/g, '_')
  anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
