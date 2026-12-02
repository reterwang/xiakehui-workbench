export interface PackageFile { name: string; webkitRelativePath?: string }

/** The explicit clean-directory contract is one main file with a resource subfolder. */
export function previewDocumentPackages(files: PackageFile[]) {
  const folders = new Map<string, { documents: number; resources: number }>()
  const image = /\.(png|jpe?g|gif|webp|bmp|svg|tiff?)$/i
  for (const file of files) {
    const parts = (file.webkitRelativePath || file.name).split('/')
    const resourceIndex = parts.lastIndexOf('图片和附件')
    const folder = resourceIndex >= 0 ? parts.slice(0, resourceIndex).join('/') : parts.slice(0, -1).join('/')
    const row = folders.get(folder) || { documents: 0, resources: 0 }
    if (resourceIndex >= 0) row.resources++
    else if (!image.test(file.name)) row.documents++
    folders.set(folder, row)
  }
  const packages = [...folders.entries()].filter(([, row]) => row.resources > 0)
  return {
    packages: packages.filter(([, row]) => row.documents === 1).length,
    ambiguous: packages.filter(([, row]) => row.documents !== 1).length,
    resources: packages.reduce((sum, [, row]) => sum + row.resources, 0),
  }
}
