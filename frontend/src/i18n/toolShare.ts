const zh = {
  skills: '共享技能', mcp: '共享 MCP 服务', share: '共享', add: '添加共享',
  source: '来源', available: '可使用', unavailable: '暂不可用', remove: '取消共享',
  removeConfirm: '取消共享后，其他成员将无法继续调用该资源，确认取消？',
  empty: '还没有共享资源', failed: '共享资源操作失败', saved: '共享设置已更新',
  select: '选择资源', selectOrg: '选择共享空间',
  hint: '成员可在自己的智能体中选用；源资源由原管理者维护。',
  mcpHint: '成员统一使用已配置的连接和凭据；OAuth 使用发起共享者在来源空间的授权。',
  skillHint: '使用技能时，请在智能体中选择已安装该技能的沙箱。未安装或停用时不可执行。',
  noOrgs: '没有可共享的空间，请先加入共享空间并取得编辑或管理权限。',
}
const en: typeof zh = {
  skills: 'Shared skills', mcp: 'Shared MCP services', share: 'Share', add: 'Share a resource',
  source: 'Source', available: 'Available', unavailable: 'Unavailable', remove: 'Stop sharing',
  removeConfirm: 'Members will no longer be able to call this resource. Stop sharing?',
  empty: 'No shared resources', failed: 'Shared resource operation failed', saved: 'Sharing updated',
  select: 'Select a resource', selectOrg: 'Select a shared space',
  hint: 'Members can select these in their own agents. Source managers maintain the resources.',
  mcpHint: 'Members use the configured connection and credentials. OAuth uses the sharing manager’s authorization in the source workspace.',
  skillHint: 'Select a sandbox with this skill installed in your agent. Uninstalled or disabled skills cannot run.',
  noOrgs: 'Join a shared space with editor or admin permission first.',
}
export const toolShareMessages = { zh, en }
