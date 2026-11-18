type SkillSelectionOption = {
  name: string
  runtime_name?: string
  selectable: boolean
  installed?: boolean
  installStatus?: string
}

export function skillSelectionValue(skill: Pick<SkillSelectionOption, 'name' | 'runtime_name'>): string {
  return skill.runtime_name || skill.name
}

// Use the same resource identity for checkboxes, persisted selections and runs.
// Legacy names are safe to translate only when the catalog has one match.
export function normalizeSkillSelections(selected: string[], catalog: SkillSelectionOption[]): string[] {
  const usable = new Set(catalog
    .filter(skill => skill.selectable || (skill.installed && ['installing', 'removing'].includes(skill.installStatus || '')))
    .map(skillSelectionValue))
  const normalized = selected.flatMap(value => {
    if (usable.has(value)) return [value]
    const matches = catalog.filter(skill => skill.name === value)
    if (matches.length !== 1) return []
    const resolved = skillSelectionValue(matches[0]!)
    return usable.has(resolved) ? [resolved] : []
  })
  return [...new Set(normalized)]
}
