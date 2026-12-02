// Package contentrefs normalizes explicit resource references without guessing
// ownership or downloading arbitrary URLs.
package contentrefs

import (
	"html"
	"regexp"
	"strings"
)

var (
	markdownImage = regexp.MustCompile(`!\[[^\]\n]*\]\(\s*<?([^\s)>]+)>?(?:\s+"[^"]*")?\s*\)`)
	htmlImage     = regexp.MustCompile(`(?is)<img\b[^>]*?\bsrc\s*=\s*["']([^"']+)["'][^>]*>`)
	markdownLink  = regexp.MustCompile(`!?\[[^\]\n]*\]\(\s*<?([^\s)>]+)>?(?:\s+"[^"]*")?\s*\)`)
	htmlLink      = regexp.MustCompile(`(?is)<(?:img|a)\b[^>]*?\b(?:src|href)\s*=\s*["']([^"']+)["'][^>]*>`)
	fencedCode    = regexp.MustCompile("(?ms)^[ \\t]{0,3}```[^\\n]*\\n.*?^[ \\t]{0,3}```[ \\t]*(?:\\n|$)|" +
		"^[ \\t]{0,3}~~~[^\\n]*\\n.*?^[ \\t]{0,3}~~~[ \\t]*(?:\\n|$)")
	inlineCode = regexp.MustCompile("`[^`\\n]+`")
)

func outsideCode(body string) string {
	masked := []byte(body)
	for _, pattern := range []*regexp.Regexp{fencedCode, inlineCode} {
		for _, span := range pattern.FindAllStringIndex(string(masked), -1) {
			for i := span[0]; i < span[1]; i++ {
				if masked[i] != '\n' {
					masked[i] = ' '
				}
			}
		}
	}
	return string(masked)
}

// References returns distinct explicit Markdown/HTML targets outside code examples.
func References(body string) []string {
	seen := map[string]bool{}
	var out []string
	for _, pattern := range []*regexp.Regexp{markdownLink, htmlLink} {
		for _, match := range pattern.FindAllStringSubmatch(outsideCode(body), -1) {
			ref := html.UnescapeString(strings.TrimSpace(match[1]))
			if ref != "" && !seen[ref] && !strings.HasPrefix(ref, "data:") {
				seen[ref] = true
				out = append(out, ref)
			}
		}
	}
	return out
}

// RewriteImages changes only complete image targets. Ordinary prose, links,
// and tokens that merely share a prefix are left untouched.
func RewriteImages(body string, targets map[string]string) string {
	for _, pattern := range []*regexp.Regexp{markdownImage, htmlImage} {
		matches := pattern.FindAllStringSubmatchIndex(outsideCode(body), -1)
		for i := len(matches) - 1; i >= 0; i-- {
			m := matches[i]
			if replacement, ok := targets[html.UnescapeString(body[m[2]:m[3]])]; ok {
				body = body[:m[2]] + replacement + body[m[3]:]
			}
		}
	}
	return body
}
