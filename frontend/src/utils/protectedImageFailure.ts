const messages = {
  'zh-CN': ['图片暂不可访问，请联系管理员检查权限。', '图片不存在或已被移除。', '图片加载失败，请刷新后重试。'],
  'zh-TW': ['圖片暫不可存取，請聯絡管理員檢查權限。', '圖片不存在或已被移除。', '圖片載入失敗，請重新整理後再試。'],
  'en-US': ['Image unavailable. Contact an administrator to check access.', 'Image not found or removed.', 'Image failed to load. Refresh to retry.'],
  'ja-JP': ['画像にアクセスできません。管理者に権限をご確認ください。', '画像が存在しないか、削除されています。', '画像を読み込めませんでした。再読み込みしてください。'],
  'ko-KR': ['이미지에 접근할 수 없습니다. 관리자에게 권한을 확인해 주세요.', '이미지가 없거나 삭제되었습니다.', '이미지를 불러오지 못했습니다. 새로고침해 주세요.'],
  'ru-RU': ['Изображение недоступно. Обратитесь к администратору для проверки доступа.', 'Изображение не найдено или удалено.', 'Не удалось загрузить изображение. Обновите страницу.'],
} as const;

export function protectedImageFailureText(status?: number): string {
  let locale = 'zh-CN';
  try { locale = localStorage.getItem('locale') || locale; } catch { /* Default when storage is unavailable. */ }
  const text = messages[locale as keyof typeof messages] || messages['en-US'];
  return text[status === 401 || status === 403 ? 0 : status === 404 ? 1 : 2];
}
