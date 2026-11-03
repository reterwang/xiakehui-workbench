import JSZip from 'jszip'
import { productionAPI, type ProductionDocument, type ProductionDetail } from '@/api/production'
import { unitText } from './units'

export function safePart(value: string) {
  return value.replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_').replace(/[. ]+$/g, '').slice(0, 100) || '资料'
}
export function exportPath(document: ProductionDocument) {
  const directory = document.source_path.split(/[\\/]/).filter(p => p.trim() && p !== '.' && p !== '..').map(safePart)
  return [...directory, `${safePart(document.title)}--${document.id}`].join('/')
}
export function markdownResult(result: Record<string, unknown>) {
  const d = result.document as ProductionDocument
  const blocks = result.blocks as ProductionDetail['blocks']
  const units = result.units as ProductionDetail['units']
  return `# ${d.title}\n\n> 生产成果，尚未审核发布。\n\n资料类型：${d.document_type}\n业务领域：${d.domain}\n业务场景：${d.scenario}\n来源目录：${d.source_path}\n来源：${d.source_url}\n资料时间：${d.document_time}\n来源版本：${d.source_version}\n\n## 完整原文\n\n${d.body}\n\n## 单元标注\n\n` + units.map((u, i) => `### 单元 ${i + 1}\n\n标签：${u.tags.join('、') || '未匹配'}\n原文块：${u.start_block}–${u.end_block}\n\n${unitText(u, blocks)}`).join('\n\n')
}
export async function exportLibrary(documents: ProductionDocument[], name: string, check: () => void = () => {}) {
  const zip = new JSZip()
  const manifest: { id: string; title: string; path: string; status: string; error?: string }[] = []
  for (const document of documents) {
    check()
    // A failed request must abort the download rather than silently omit a source.
    const detail = await productionAPI.detail(document.id)
    check()
    const run = detail.runs[0]
    const path = exportPath(detail.document)
    const status = run?.status || 'unprocessed'
    zip.file(`${path}.original.md`, detail.document.body)
    if (status === 'succeeded' && run) {
      const result = await productionAPI.export(document.id, run.id)
      check()
      zip.file(`${path}.production.json`, JSON.stringify(result, null, 2))
      zip.file(`${path}.production.md`, markdownResult(result))
    } else {
      zip.file(`${path}.source.json`, JSON.stringify({ document: detail.document, blocks: detail.blocks, status, error: run?.error, publication_status: 'not_published' }, null, 2))
    }
    manifest.push({ id: document.id, title: document.title, path, status, error: run?.error })
  }
  zip.file('导出清单.json', JSON.stringify({ library: name, exported_at: new Date().toISOString(), documents: manifest }, null, 2))
  zip.file('说明.txt', '所有资料均包含完整原文。仅最新任务成功的资料包含生产成果；未处理、失败或处理中的资料仅包含原文和来源信息，状态见导出清单。生产完成不代表已审核发布。文件名附加资料标识以避免同名覆盖。')
  const blob = await zip.generateAsync({ type: 'blob', compression: 'DEFLATE' })
  check()
  const url = URL.createObjectURL(blob), a = document.createElement('a')
  a.href = url; a.download = `${safePart(name)}.zip`; a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
