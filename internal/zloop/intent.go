package zloop

import "regexp"

var (
	zloopKeyword = regexp.MustCompile(`(?i)\bzloop\b`)
	zloopDenial  = regexp.MustCompile(`(?i)(?:(?:不要|不用|别|禁止|无需|不许)[ \t]*(?:用|使用|调用|通过)?[ \t]*zloop\b|(?:do not|don['’]t|never)[ \t]+(?:use|call)[ \t]+zloop\b|without[ \t]+zloop\b)`)
)

func AllowsToolsForTurn(userInput string) bool {
	return zloopKeyword.MatchString(userInput) && !zloopDenial.MatchString(userInput)
}
