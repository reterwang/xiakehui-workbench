package wiki

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/types"
)

const parentLinkSetting = "wiki_parent_url"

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

func (c *Connector) ResolveParentResource(
	ctx context.Context, config *types.DataSourceConfig, link string,
) (types.Resource, error) {
	token, canonicalURL, err := parseWikiParentLink(link)
	if err != nil {
		return types.Resource{}, err
	}
	feishuConfig, err := core.ParseFeishuConfig(config, c.region)
	if err != nil {
		return types.Resource{}, err
	}
	client := core.NewClient(feishuConfig)
	if err := client.Ping(ctx); err != nil {
		return types.Resource{}, fmt.Errorf("Feishu connection failed: %w", err)
	}
	node, err := client.GetWikiNode(ctx, "", token)
	if err != nil {
		return types.Resource{}, fmt.Errorf("cannot read the Feishu parent page with this app: %w", err)
	}
	if !wikiSpaceID.MatchString(node.SpaceID) || node.NodeToken != token {
		return types.Resource{}, errors.New("Feishu did not return a valid Wiki parent node for this link")
	}
	children, err := client.ListWikiNodes(ctx, node.SpaceID, node.NodeToken)
	if err != nil {
		return types.Resource{}, fmt.Errorf("cannot list children of the Feishu parent page with this app: %w", err)
	}
	if node.HasChild && len(children) == 0 {
		return types.Resource{}, errors.New("the Feishu parent page has children but none are visible to this app")
	}
	resource := c.wikiNodeToResource(node.SpaceID, node)
	resource.URL = canonicalURL
	resource.HasChildren = len(children) > 0
	return resource, nil
}

func validateParentSelection(config *types.DataSourceConfig, resourceIDs []string) (bool, error) {
	setting, exists := config.Settings[parentLinkSetting]
	if !exists {
		return false, nil
	}
	link, _ := setting.(string)
	token, _, err := parseWikiParentLink(link)
	if err != nil {
		return true, err
	}
	if len(resourceIDs) == 1 {
		spaceID, nodeToken := parseWikiResourceID(resourceIDs[0])
		if wikiSpaceID.MatchString(spaceID) && nodeToken == token {
			return true, nil
		}
	}
	return true, errors.New("Feishu Wiki scope must contain only the validated parent page")
}
