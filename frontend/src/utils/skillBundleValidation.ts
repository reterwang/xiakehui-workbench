import JSZip from 'jszip'

export type SkillBundleIssue = 'invalidZip' | 'missingManifest'

/** Check archive structure before a gateway can replace the server's validation error. */
export async function checkSkillBundle(file: Blob): Promise<SkillBundleIssue | null> {
  let archive: JSZip
  try {
    // Read the directory only. Manifest contents, paths and limits are still
    // validated by the server; do not decompress uploaded entries here.
    archive = await JSZip.loadAsync(await file.arrayBuffer())
  } catch {
    return 'invalidZip'
  }
  const hasManifest = Object.values(archive.files).some(
    (entry) => !entry.dir && /(?:^|[/\\])SKILL\.md$/.test(entry.name),
  )
  return hasManifest ? null : 'missingManifest'
}
