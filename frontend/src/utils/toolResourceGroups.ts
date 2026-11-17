export const TOOL_RESOURCE_GROUPS = ['builtin', 'mine', 'shared'] as const
export type ToolResourceGroup = typeof TOOL_RESOURCE_GROUPS[number]

export function groupToolResources<T extends { resource_group?: ToolResourceGroup }>(rows: T[]) {
  return TOOL_RESOURCE_GROUPS.map(key => ({ key, rows: rows.filter(row => (row.resource_group || 'mine') === key) }))
}
