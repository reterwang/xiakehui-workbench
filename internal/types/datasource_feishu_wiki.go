package types

import (
	"errors"
	"fmt"
)

// Feishu Wiki parent settings describe the roots of a data source's sync scope.
const (
	FeishuWikiParentURLSetting  = "wiki_parent_url"
	FeishuWikiParentURLsSetting = "wiki_parent_urls"
	FeishuWikiLinkModesSetting  = "wiki_link_modes"
	FeishuWikiChildren          = "children"
	FeishuWikiSinglePage        = "single_page"
	MaxFeishuWikiParents        = 20
)

// NormalizeFeishuWikiLinkModes keeps legacy links in children mode.
func NormalizeFeishuWikiLinkModes(modes []string, count int) ([]string, error) {
	if modes == nil {
		modes = make([]string, count)
		for i := range modes {
			modes[i] = FeishuWikiChildren
		}
	}
	if len(modes) != count {
		return nil, errors.New("飞书链接与同步模式数量不一致")
	}
	for i, mode := range modes {
		if mode != FeishuWikiChildren && mode != FeishuWikiSinglePage {
			return nil, fmt.Errorf("第 %d 条飞书链接的同步模式无效", i+1)
		}
	}
	return modes, nil
}

func (c *DataSourceConfig) FeishuWikiLinkModes(count int) ([]string, error) {
	raw, exists := c.Settings[FeishuWikiLinkModesSetting]
	if !exists {
		return NormalizeFeishuWikiLinkModes(nil, count)
	}
	switch values := raw.(type) {
	case []string:
		return NormalizeFeishuWikiLinkModes(values, count)
	case []interface{}:
		modes := make([]string, len(values))
		for index, value := range values {
			mode, ok := value.(string)
			if !ok {
				return nil, errors.New("飞书链接的同步模式无效")
			}
			modes[index] = mode
		}
		return NormalizeFeishuWikiLinkModes(modes, count)
	default:
		return nil, errors.New("飞书链接的同步模式无效")
	}
}

// FeishuWikiParentURLs reads the configured parent links or the legacy single link.
func (c *DataSourceConfig) FeishuWikiParentURLs() ([]string, error) {
	single, hasSingle := c.Settings[FeishuWikiParentURLSetting]
	multiple, hasMultiple := c.Settings[FeishuWikiParentURLsSetting]
	invalid := errors.New("invalid Feishu Wiki parent links")
	if hasSingle {
		link, ok := single.(string)
		if !ok || hasMultiple {
			return nil, invalid
		}
		return []string{link}, nil
	}
	if !hasMultiple {
		return nil, nil
	}
	var links []string
	switch values := multiple.(type) {
	case []string:
		links = values
	case []interface{}:
		links = make([]string, 0, len(values))
		for _, value := range values {
			link, ok := value.(string)
			if !ok {
				return nil, invalid
			}
			links = append(links, link)
		}
	default:
		return nil, invalid
	}
	if len(links) == 0 || len(links) > MaxFeishuWikiParents {
		return nil, invalid
	}
	return links, nil
}
