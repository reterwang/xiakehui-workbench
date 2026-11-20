package zloop

import (
	"regexp"
	"strings"
)

var (
	zloopRequest = regexp.MustCompile(`(?i)^(?:(?:请(?:你)?[ \t]*)?(?:帮我[ \t]*)?(?:先[ \t]*)?(?:用|使用|通过|调用)[ \t]*zloop(?:[ \t]*$|[ \t]*[:：]|[ \t]*(?:帮我[ \t]*)?(?:查|搜索|搜|检索|看|获取|读取|列出|找|下载|上传|创建|提交|更新|导出|运行|执行|分析|操作|发送|撤销))|(?:please[ \t]+)?(?:use|call)[ \t]+zloop(?:[ \t]*$|[ \t]*:|[ \t]+to[ \t]+)|@?zloop[ \t]*[:：])`)
	zloopDenial  = regexp.MustCompile(`(?i)(?:(?:不要|不用|别|禁止|无需|不许)[ \t]*(?:用|使用|调用|通过)?[ \t]*zloop\b|(?:do not|don['’]t|never)[ \t]+(?:use|call)[ \t]+zloop\b|without[ \t]+zloop\b)`)
)

func ExplicitlyRequested(userInput string) bool {
	userInput = strings.TrimSpace(userInput)
	return zloopRequest.MatchString(userInput) && !zloopDenial.MatchString(userInput)
}
