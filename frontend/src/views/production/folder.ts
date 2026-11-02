import type { ProductionDocument } from '@/api/production'

export function folderMetadata(path: string): Partial<ProductionDocument> {
  const parts = path.split('/')
  if (parts.length < 3 || parts.some(p => !p.trim() || p === '.' || p === '..')) {
    throw new Error('目录须为“资料类型 / 业务领域 / … / 文件”')
  }
  const filename = parts.at(-1)!
  if (!/\.(md|markdown|txt)$/i.test(filename)) throw new Error('仅支持 Markdown／文本文件')
  const title = filename.replace(/\.[^.]+$/, '')
  if (!title.trim() || new TextEncoder().encode(title).length > 300) throw new Error('标题为空或超过 300 字节')
  const document_type = parts[0]!.replace(/^\d+[-_、.\s]+/, '').trim()
  if (!document_type) throw new Error('资料类型目录为空')
  return { title, document_type, domain: parts[1]!, source_path: parts.slice(0, -1).join('/') }
}
