import { useI18n } from 'vue-i18n'

const zh = {
  update: '更新技能', history: '历史版本', current: '当前版本', back: '返回当前版本',
  view: '查看文件', rollback: '回滚到此版本', confirmRollback: '确认回滚',
  rollbackHint: '回滚将以此版本的文件创建一条新修订，保留技能引用、共享关系及启停状态。',
  updateHint: '上传新版 ZIP 或填写来源地址。技能名称须保持一致，确认后更新原技能。',
  confirmHint: '请核对新版信息。确认后发布，原技能引用、共享关系及启停状态继续保留。',
  confirm: '确认更新', success: '技能已更新', rollbackSuccess: '已回滚技能',
  revision: '修订', version: '版本', noVersion: '未声明版本', empty: '暂无历史版本',
  failed: '读取历史版本失败', retry: '重试', more: '加载更早版本',
  initial: '初始版本', updated: '更新', rolledBack: '回滚',
  historical: '历史文件', publishingFailed: '更新失败，请重试；若技能已被更新，请返回重新上传。',
  rollbackFailed: '回滚失败，请刷新版本列表后重试。', previous: '当前', next: '新版',
}
const en: Record<keyof typeof zh, string> = {
  update: 'Update skill', history: 'Version history', current: 'Current version', back: 'Back to current',
  view: 'View files', rollback: 'Restore this version', confirmRollback: 'Confirm restore',
  rollbackHint: 'Restoring creates a new revision using these files. References, sharing and availability are preserved.',
  updateHint: 'Upload a new ZIP or enter a source URL. Keep the skill name unchanged, then confirm the update.',
  confirmHint: 'Review the new version before publishing. References, sharing and availability are preserved.',
  confirm: 'Confirm update', success: 'Skill updated', rollbackSuccess: 'Skill restored',
  revision: 'Revision', version: 'Version', noVersion: 'No version declared', empty: 'No version history',
  failed: 'Could not load version history', retry: 'Retry', more: 'Load older versions',
  initial: 'Initial version', updated: 'Update', rolledBack: 'Restore',
  historical: 'Historical files', publishingFailed: 'Update failed. Retry, or upload again if the current version changed.',
  rollbackFailed: 'Restore failed. Refresh the history and try again.', previous: 'Current', next: 'New',
}

export function useSkillVersionText() {
  const { locale } = useI18n()
  return (key: keyof typeof zh) => (String(locale?.value || 'zh-CN').startsWith('zh') ? zh : en)[key]
}
