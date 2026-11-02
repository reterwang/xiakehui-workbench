package production

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Blocks partitions the entire input, including blank lines. Fenced code and
// contiguous tables/lists stay together. Models may group adjacent blocks.
func Blocks(body string) []Block {
	result := []Block{}
	start, offset := 0, 0
	fence, chapter := "", ""
	flush := func(end int) {
		if end <= start {
			return
		}
		text := body[start:end]
		trim := strings.TrimSpace(text)
		if strings.HasPrefix(trim, "#") {
			chapter = strings.TrimSpace(strings.TrimLeft(strings.SplitN(trim, "\n", 2)[0], "#"))
		}
		result = append(result, Block{ID: len(result) + 1, Start: start, End: end, Chapter: chapter, Text: text})
		start = end
	}
	for _, line := range strings.SplitAfter(body, "\n") {
		trim := strings.TrimSpace(line)
		if fence == "" && strings.HasPrefix(trim, "#") && offset > start {
			flush(offset)
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			marker := trim[:3]
			if fence == "" {
				fence = marker
			} else if marker == fence {
				fence = ""
			}
		}
		offset += len(line)
		if trim == "" && fence == "" {
			flush(offset)
		}
	}
	flush(len(body))
	return result
}

func ValidateUnits(units []Unit, blocks []Block, tags []Tag) error {
	allowed := map[string]bool{}
	for _, t := range tags {
		allowed[t.Key] = true
	}
	next := 1
	if len(units) == 0 {
		return fmt.Errorf("没有返回内容单元")
	}
	for _, u := range units {
		if u.Start != next || u.End < u.Start || u.End > len(blocks) {
			return fmt.Errorf("单元范围遗漏、重叠或越界：期望块 %d", next)
		}
		seen := map[string]bool{}
		for _, key := range u.Tags {
			if !allowed[key] || seen[key] {
				return fmt.Errorf("标签不在本次正式字典中或重复：%s", key)
			}
			seen[key] = true
		}
		if len(u.Candidates) > 1200 {
			return fmt.Errorf("单元候选标签过多")
		}
		for _, c := range u.Candidates {
			if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Definition) == "" || strings.TrimSpace(c.Reason) == "" || len(c.Name) > 120 || len(c.Definition) > 2000 || len(c.Reason) > 2000 {
				return fmt.Errorf("候选标签缺少定义、原因或超出长度")
			}
		}
		next = u.End + 1
	}
	if next != len(blocks)+1 {
		return fmt.Errorf("原文尾部未被内容单元覆盖")
	}
	return nil
}

func validateDocument(d Document) error {
	if !utf8.ValidString(d.Body) || strings.TrimSpace(d.Body) == "" || len(d.Body) > 120000 {
		return fmt.Errorf("正文须为有效 UTF-8，且不超过 120 KB")
	}
	if strings.TrimSpace(d.Title) == "" || len(d.Title) > 300 {
		return fmt.Errorf("请填写不超过 300 字节的资料标题")
	}
	if strings.TrimSpace(d.Domain) == "" || strings.TrimSpace(d.DocumentType) == "" || strings.TrimSpace(d.SourcePath) == "" {
		return fmt.Errorf("请填写业务领域、资料类型和来源目录")
	}
	if len(Blocks(d.Body)) > 400 {
		return fmt.Errorf("资料超过 400 个结构块，请按原有章节分批导入")
	}
	for _, b := range Blocks(d.Body) {
		if len(b.Text) > 18000 {
			return fmt.Errorf("单个原文结构块超过 18 KB，请在来源中补充合理段落后导入")
		}
	}
	for _, v := range []string{d.SourceURL, d.SourceID, d.SourceVersion, d.SourcePath, d.DocumentType, d.Domain, d.Scenario, d.DocumentTime} {
		if len(v) > 2000 {
			return fmt.Errorf("资料属性过长")
		}
	}
	if d.SourceURL != "" && !strings.HasPrefix(d.SourceURL, "https://") && !strings.HasPrefix(d.SourceURL, "http://") {
		return fmt.Errorf("来源链接须为 http 或 https 地址")
	}
	return nil
}
