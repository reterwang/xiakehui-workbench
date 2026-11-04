const legacyFailure = '生产未完成：模型调用、返回结构或内容覆盖校验失败。请核对模型配置后重新处理；原文已保留。'

export const productionRetryHint = '你可以使用当前模型或重新选择模型后重试，历史处理记录会保留。'

export function productionFailureMessage(error?: string): string {
  return !error || error === legacyFailure ? '本次打标未完成，原文已保留。' : error
}
