package zloop

import (
	"regexp"
	"strings"
)

var zloopDenial = regexp.MustCompile(`(?i)(?:(?:不要|不用|别|禁止|无需|不许)[ \t]*` +
	`(?:用|使用|调用|通过)?[ \t]*zloop\b|(?:do not|don['’]t|never)[ \t]+` +
	`(?:use|call)[ \t]+zloop\b|without[ \t]+zloop\b)`)

// AllowsToolsForTurn permits discovery without a keyword while honoring an explicit refusal.
// The agent's Zloop selection and the caller's authorization are checked separately.
func AllowsToolsForTurn(userInput string) bool {
	return strings.TrimSpace(userInput) != "" && !zloopDenial.MatchString(userInput)
}
