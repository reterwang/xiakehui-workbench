package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/Tencent/WeKnora/internal/contentrefs"
	"github.com/Tencent/WeKnora/internal/types"
)

var errUserExportPermission = errors.New(
	"the authorized Feishu account does not have export permission for this document",
)

func (c *Client) checkExportPermission(ctx context.Context, token, objType string) error {
	query := url.Values{"type": {objType}, "action": {"export"}}
	path := "/open-apis/drive/v1/permissions/" + url.PathEscape(token) + "/members/auth?" + query.Encode()
	var response struct {
		ApiResponse
		Data struct {
			Allowed bool `json:"auth_result"`
		} `json:"data"`
	}
	if err := c.DoRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return err
	}
	if response.Code != 0 {
		return fmt.Errorf("check export permission: code=%d msg=%s", response.Code, response.Msg)
	}
	if !response.Data.Allowed {
		return errUserExportPermission
	}
	return nil
}

// ExportDocxWithAttachments reads native Markdown and its media after checking export permission.
func ExportDocxWithAttachments(
	ctx context.Context, client *Client, input DocxFetchInput,
) ([]*types.FetchedItem, error) {
	if err := client.checkExportPermission(ctx, input.ObjToken, "docx"); err != nil {
		return nil, err
	}
	markdown, err := client.fetchUserDocxMarkdown(ctx, input.ObjToken)
	if err != nil {
		return nil, err
	}
	blocks, err := client.listDocumentBlocks(ctx, input.ObjToken)
	if err != nil {
		return nil, fmt.Errorf("list attachments for %s: %w", input.Title, err)
	}
	title := strings.TrimSpace(SanitizeFileName(input.Title))
	if title == "" || title == "." || title == ".." {
		title = SanitizeFileName(input.DocToken)
	}
	mediaDir := path.Join(title, "图片和附件")
	var children []*types.FetchedItem
	var attachmentIDs, replacements []string
	imageTargets := map[string]string{}
	seen := make(map[string]struct{})
	for _, block := range blocks {
		var token, name, kind string
		switch {
		case block.File != nil:
			token, name, kind = block.File.Token, block.File.Name, "file"
		case block.Image != nil:
			token, kind = block.Image.Token, "image"
		case block.Board != nil:
			token, kind = block.Board.Token, "board"
		}
		if token == "" {
			continue
		}
		childID := types.SubtreeChildID(input.DocToken, kind, token)
		if _, exists := seen[childID]; exists {
			continue
		}
		seen[childID] = struct{}{}
		data, err := client.downloadUserDocxMedia(ctx, kind, token)
		if err != nil {
			return nil, fmt.Errorf("download Feishu %s %s: %w", kind, name, err)
		}
		fileLink := "https://feishu.cn/file/" + token
		contentType := http.DetectContentType(data)
		if kind != "file" {
			ext, imageType, usable := SupportedImageExt(data)
			if !usable {
				return nil, fmt.Errorf("unsupported Feishu %s content type %s", kind, imageType)
			}
			name = SanitizeFileName(token) + ext
			contentType = imageType
			if len(data) <= maxInlineImageBytes {
				uri := "data:" + imageType + ";base64," + base64.StdEncoding.EncodeToString(data)
				imageTargets[token] = uri
				imageTargets[fileLink] = uri
				if kind == "board" {
					replacements = append(replacements, `<whiteboard token="`+token+`"></whiteboard>`, "![画板]("+uri+")")
				} else {
					replacements = append(replacements, "("+fileLink+")", "("+uri+")")
				}
			}
		}
		if name == "" {
			name = token
		}
		attachmentIDs = append(attachmentIDs, childID)
		children = append(children, &types.FetchedItem{
			ExternalID: childID, Title: name, FileName: path.Join(mediaDir, SanitizeFileName(name)),
			Content: data, URL: input.URL, ContentType: contentType, SourceResourceID: input.ResourceID,
			UpdatedAt: input.EditTime, CreatedAt: input.CreateTime,
			Metadata: map[string]string{
				"channel": types.ChannelFeishu, "parent_doc_id": input.DocToken,
				"parent_node_token": input.DocToken, "attachment": "true",
			},
		})
	}
	main := &types.FetchedItem{
		ExternalID: input.DocToken, Title: input.Title, FileName: title + ".md",
		Content: []byte(markdown), ContentType: "text/markdown", URL: input.URL, SourceResourceID: input.ResourceID,
		UpdatedAt: input.EditTime, CreatedAt: input.CreateTime, Metadata: input.BaseMeta,
	}
	if len(attachmentIDs) > 0 {
		main.FileName = path.Join(title, main.FileName)
		if main.Metadata == nil {
			main.Metadata = make(map[string]string)
		}
		ids, _ := json.Marshal(attachmentIDs)
		main.Metadata["attachment_ids"] = string(ids)
	}
	if len(replacements) > 0 {
		main.Content = []byte(contentrefs.RewriteImages(strings.NewReplacer(replacements...).Replace(markdown),
			imageTargets))
	}
	return append(children, main), nil
}

func (c *Client) fetchUserDocxMarkdown(ctx context.Context, token string) (string, error) {
	var response struct {
		ApiResponse
		Data struct {
			Document struct {
				Content string `json:"content"`
			} `json:"document"`
		} `json:"data"`
	}
	endpoint := "/open-apis/docs_ai/v1/documents/" + url.PathEscape(token) + "/fetch"
	payload := map[string]string{"format": "markdown"}
	if err := c.DoRequest(ctx, http.MethodPost, endpoint, payload, &response); err != nil {
		return "", fmt.Errorf("export Feishu Markdown: %w", err)
	}
	if response.Code != 0 {
		return "", fmt.Errorf("export Feishu Markdown: code=%d msg=%s", response.Code, response.Msg)
	}
	if strings.TrimSpace(response.Data.Document.Content) == "" {
		return "", errors.New("empty Markdown document from Feishu")
	}
	return response.Data.Document.Content, nil
}

func (c *Client) downloadUserDocxMedia(ctx context.Context, kind, token string) ([]byte, error) {
	var data []byte
	var err error
	if kind == "board" {
		endpoint := "/open-apis/board/v1/whiteboards/" + url.PathEscape(token) + "/download_as_image"
		data, err = c.downloadRawBytes(ctx, endpoint)
	} else {
		data, err = c.downloadMediaFile(ctx, token)
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("empty media file from Feishu")
	}
	return data, nil
}
