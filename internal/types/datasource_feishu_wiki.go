package types

import "errors"

// Feishu Wiki parent settings describe the roots of a data source's sync scope.
const (
	FeishuWikiParentURLSetting  = "wiki_parent_url"
	FeishuWikiParentURLsSetting = "wiki_parent_urls"
	MaxFeishuWikiParents        = 20
)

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
