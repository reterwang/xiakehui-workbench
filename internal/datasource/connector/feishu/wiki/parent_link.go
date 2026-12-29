package wiki

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/types"
)

const parentLinkSetting = types.FeishuWikiParentURLSetting

var (
	wikiNodePath = regexp.MustCompile(`^/wiki/([A-Za-z0-9_-]+)/?$`)
	wikiSpaceID  = regexp.MustCompile(`^[0-9]+$`)
)

func parseWikiParentLink(link string) (string, string, error) {
	invalid := errors.New("enter an HTTPS Feishu Wiki page link with a /wiki/ path")
	parsed, err := url.Parse(strings.TrimSpace(link))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return "", "", invalid
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "feishu.cn" && !strings.HasSuffix(host, ".feishu.cn") &&
		host != "doubao.com" && !strings.HasSuffix(host, ".doubao.com") {
		return "", "", invalid
	}
	match := wikiNodePath.FindStringSubmatch(parsed.EscapedPath())
	if len(match) != 2 {
		return "", "", invalid
	}
	canonical := url.URL{Scheme: "https", Host: host, Path: "/wiki/" + match[1]}
	return match[1], canonical.String(), nil
}

// ResolveParentResource validates one Wiki parent link and returns its resource.
func (c *Connector) ResolveParentResource(
	ctx context.Context, config *types.DataSourceConfig, link string,
) (types.Resource, error) {
	resources, err := c.ResolveParentResources(ctx, config, []string{link})
	if err != nil {
		return types.Resource{}, err
	}
	return resources[0], nil
}

// ResolveParentResources validates the supplied Wiki parents as a non-overlapping sync scope.
func (c *Connector) ResolveParentResources(
	ctx context.Context, config *types.DataSourceConfig, links []string, modes ...string,
) ([]types.Resource, error) {
	modes, err := types.NormalizeFeishuWikiLinkModes(modes, len(links))
	if err != nil {
		return nil, err
	}
	client, _, err := c.client(ctx, config)
	if err != nil {
		return nil, err
	}
	return c.resolveParentResources(ctx, client, links, modes)
}

type wikiParent struct {
	node core.WikiNode
	url  string
}

func wikiParentRowError(index, count int, err error) error {
	if count == 1 {
		return err
	}
	return fmt.Errorf("第 %d 条飞书父文档链接：%w", index+1, err)
}

func wikiParentCovered(index, covering int) error {
	return &datasource.FeishuWikiScopeError{
		Message: fmt.Sprintf("第 %d 条飞书父文档链接已包含在第 %d 条链接的同步范围内，请移除重复项", index+1, covering+1),
	}
}

func (c *Connector) resolveParentResources(
	ctx context.Context, client *core.Client, links, modes []string,
) ([]types.Resource, error) {
	parents, err := resolveParentNodes(ctx, client, links, modes)
	if err != nil {
		return nil, err
	}
	resources := make([]types.Resource, 0, len(parents))
	for index, parent := range parents {
		node := parent.node
		resource := c.wikiNodeToResource(node.SpaceID, node)
		resource.URL = parent.url
		if modes[index] == types.FeishuWikiSinglePage {
			if !core.IsSupportedDocType(node.ObjType) {
				return nil, wikiParentRowError(index, len(links), &datasource.FeishuWikiScopeError{
					Message: "此飞书页面的文件类型暂不支持单页面同步",
				})
			}
			if client.UsesUserToken() && node.ObjType != "file" {
				if err := client.CheckExportPermission(ctx, node.ObjToken, node.ObjType); err != nil {
					return nil, wikiParentRowError(index, len(links), err)
				}
			}
			resources = append(resources, resource)
			continue
		}
		children, err := client.ListWikiNodes(ctx, node.SpaceID, node.NodeToken)
		if err != nil {
			return nil, wikiParentRowError(index, len(links),
				fmt.Errorf("cannot list children of the Feishu parent page with %s: %w",
					wikiParentIdentity(client), err))
		}
		if node.HasChild && len(children) == 0 {
			return nil, wikiParentRowError(index, len(links),
				fmt.Errorf("the Feishu parent page has children but none are visible to %s",
					wikiParentIdentity(client)))
		}
		resource.HasChildren = len(children) > 0
		resources = append(resources, resource)
	}
	return resources, nil
}

func wikiParentIdentity(client *core.Client) string {
	if client.UsesUserToken() {
		return "the authorized Feishu account"
	}
	return "this app"
}

func resolveParentNodes(ctx context.Context, client *core.Client, links, modes []string) ([]wikiParent, error) {
	if len(links) == 0 || len(links) > types.MaxFeishuWikiParents {
		return nil, fmt.Errorf("请填写 1 至 %d 条飞书父文档链接", types.MaxFeishuWikiParents)
	}
	tokens := make([]string, 0, len(links))
	parents := make([]wikiParent, len(links))
	selected := make(map[string]int, len(links))
	for index, link := range links {
		token, canonicalURL, err := parseWikiParentLink(link)
		if err != nil {
			return nil, wikiParentRowError(index, len(links), err)
		}
		if covering, exists := selected[token]; exists {
			return nil, wikiParentCovered(index, covering)
		}
		tokens = append(tokens, token)
		selected[token] = index
		parents[index].url = canonicalURL
	}
	if err := client.Ping(ctx); err != nil {
		return nil, fmt.Errorf("connect to Feishu: %w", err)
	}
	nodes := make(map[string]core.WikiNode, len(links))
	spaceDirectories := make(map[string]int)
	for index, token := range tokens {
		node, err := client.GetWikiNode(ctx, "", token)
		if err != nil {
			return nil, wikiParentRowError(index, len(links),
				fmt.Errorf("cannot read the Feishu parent page with %s: %w", wikiParentIdentity(client), err))
		}
		if !wikiSpaceID.MatchString(node.SpaceID) || node.NodeToken != token {
			return nil, wikiParentRowError(index, len(links),
				errors.New("the Feishu response did not contain a valid Wiki parent node for this link"))
		}
		parents[index].node = node
		nodes[token] = node
		if modes[index] == types.FeishuWikiChildren {
			spaceDirectories[node.SpaceID]++
		}
	}
	for index, parent := range parents {
		spaceID := parent.node.SpaceID
		directories := spaceDirectories[spaceID]
		if modes[index] == types.FeishuWikiChildren {
			directories--
		}
		if directories == 0 {
			continue
		}
		visited := map[string]bool{parent.node.NodeToken: true}
		for token := parent.node.ParentNodeID; token != ""; {
			if covering, exists := selected[token]; exists && covering != index && modes[covering] == types.FeishuWikiChildren &&
				parents[covering].node.SpaceID == spaceID {
				return nil, wikiParentCovered(index, covering)
			}
			if visited[token] {
				return nil, wikiParentRowError(index, len(links), errors.New("无法校验飞书父文档的层级：上级关系存在循环"))
			}
			visited[token] = true
			node, exists := nodes[token]
			if !exists {
				var err error
				node, err = client.GetWikiNode(ctx, spaceID, token)
				if err != nil {
					return nil, wikiParentRowError(index, len(links), fmt.Errorf("无法读取上级目录以确认链接是否重叠：%w", err))
				}
				if node.NodeToken != token || node.SpaceID != spaceID {
					return nil, wikiParentRowError(index, len(links), errors.New("无法确认飞书父文档的上级节点"))
				}
				nodes[token] = node
			}
			token = node.ParentNodeID
		}
	}
	if len(parents) == 1 {
		return parents, nil
	}
	folders := make(map[string]int, len(parents))
	for index, parent := range parents {
		if modes[index] == types.FeishuWikiSinglePage {
			continue
		}
		folder := types.NormalizeKnowledgeFolderPath(core.SanitizeFileName(parent.node.Title))
		if folder == "" {
			return nil, wikiParentRowError(index, len(links), &datasource.FeishuWikiScopeError{
				Message: "父文档名称不能作为目录名，请修改飞书标题",
			})
		}
		if previous, exists := folders[folder]; exists {
			return nil, &datasource.FeishuWikiScopeError{
				Message: fmt.Sprintf("第 %d 条和第 %d 条飞书父文档对应同一个目录名 %q，请使用不同名称的父文档",
					previous+1, index+1, folder),
			}
		}
		folders[folder] = index
	}
	return parents, nil
}

func validateParentSelection(config *types.DataSourceConfig, resourceIDs []string) ([]string, error) {
	links, err := config.FeishuWikiParentURLs()
	if err != nil || len(links) == 0 {
		return nil, err
	}
	scopeMismatch := errors.New("sync scope must contain only the validated parent pages in Feishu Wiki")
	if len(resourceIDs) != len(links) {
		return nil, scopeMismatch
	}
	seen := make(map[string]int, len(links))
	for index, link := range links {
		token, _, err := parseWikiParentLink(link)
		if err != nil {
			return nil, wikiParentRowError(index, len(links), err)
		}
		spaceID, nodeToken := parseWikiResourceID(resourceIDs[index])
		if !wikiSpaceID.MatchString(spaceID) || nodeToken != token {
			return nil, scopeMismatch
		}
		if covering, exists := seen[token]; exists {
			return nil, wikiParentCovered(index, covering)
		}
		seen[token] = index
	}
	return links, nil
}
