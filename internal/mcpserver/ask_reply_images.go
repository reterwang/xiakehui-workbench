package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"mime"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/chatimage"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/yuin/goldmark"
	markdownhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

const (
	maxAskReplyImages     = 12
	maxAskReplyImageBytes = 12 * 1024 * 1024
)

type replyImageReference struct {
	source string
	alt    string
}

type askReplyImage struct {
	ContentIndex int    `json:"content_index"`
	Alt          string `json:"alt,omitempty"`
	MIMEType     string `json:"mime_type"`
}

// HTML is only tokenized here. It is never rendered to a client or used to
// fetch an external URL. Parsing Markdown keeps image examples in code inert.
var askReplyMarkdown = goldmark.New(goldmark.WithRendererOptions(markdownhtml.WithUnsafe()))

func answerImageReferences(answer string) []replyImageReference {
	var rendered bytes.Buffer
	if err := askReplyMarkdown.Convert([]byte(answer), &rendered); err != nil {
		return nil
	}
	var images []replyImageReference
	tokenizer := html.NewTokenizer(&rendered)
	for kind := tokenizer.Next(); kind != html.ErrorToken; kind = tokenizer.Next() {
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := tokenizer.Token()
		if token.Data != "img" {
			continue
		}
		var image replyImageReference
		for _, attr := range token.Attr {
			switch attr.Key {
			case "src":
				image.source = strings.TrimSpace(attr.Val)
			case "alt":
				image.alt = attr.Val
			}
		}
		if image.source != "" {
			images = append(images, image)
		}
	}
	return images
}

func (s *Server) appendAskReplyImages(ctx context.Context, ep *types.MCPEndpoint, kbIDs []string,
	message *types.Message, refs []askReference, result *mcp.CallToolResult, structured map[string]any,
) {
	if !strings.Contains(message.Content, "![") && !strings.Contains(strings.ToLower(message.Content), "<img") &&
		len(message.Artifacts) == 0 && len(refs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	candidates := answerImageReferences(message.Content)
	artifactIndex := make(map[string]int)
	for i, artifact := range message.Artifacts {
		if artifact.Deleted() || artifact.URL == "" {
			continue
		}
		artifactIndex[artifact.URL] = i
		name := "sandbox:" + artifact.FileName
		if _, found := artifactIndex[name]; !found {
			artifactIndex[name] = i
		}
		if strings.HasPrefix(strings.ToLower(artifact.FileType), "image/") ||
			strings.HasPrefix(mime.TypeByExtension(strings.ToLower(path.Ext(artifact.FileName))), "image/") {
			candidates = append(candidates, replyImageReference{source: artifact.URL, alt: artifact.FileName})
		}
	}
	for _, ref := range refs {
		for _, image := range ref.Images {
			candidates = append(candidates, replyImageReference{source: image.URL, alt: image.Caption})
		}
	}
	if len(candidates) == 0 {
		return
	}
	bindings, _ := s.resourceCatalog.(resourceBindingLookup)
	resolver := &resourceURLResolver{server: s, ctx: ctx, endpoint: ep, bindings: bindings, selectedKBIDs: kbIDs,
		kbs: make(map[string]*resourceKBScope), files: make(map[resourceStorageKey]interfaces.FileService)}
	seen := make(map[string]bool)
	var images []askReplyImage
	usedBytes, omitted, attempts := 0, 0, 0
	for _, candidate := range candidates {
		reference := candidate.source
		if strings.HasPrefix(reference, "sandbox:") {
			if decoded, err := url.PathUnescape(reference); err == nil {
				reference = decoded
			}
		}
		index, isArtifact := artifactIndex[reference]
		isInline := strings.HasPrefix(reference, "data:image/")
		if isArtifact {
			reference = message.Artifacts[index].URL
		} else if !isInline && types.StorageReferencePattern.FindString(reference) != reference {
			continue
		}
		if seen[reference] {
			continue
		}
		seen[reference] = true
		if ctx.Err() != nil || len(images) >= maxAskReplyImages || attempts >= 2*maxAskReplyImages || usedBytes >= maxAskReplyImageBytes {
			omitted++
			continue
		}
		attempts++
		var files interfaces.FileService
		if isArtifact {
			// Only the completed, endpoint-owned message's artifacts can be
			// opened here. Knowledge files require the separate scoped grant.
			file, err := access.ResolveMessageArtifact(ctx, message, index, nil, s.resourceCatalog, access.MessageKBShareAuthorizer{})
			if err == nil && file.OwnerTenantID == ep.TenantID {
				files = resolver.fileService(ctx, file)
			}
		} else if bindings != nil {
			files = resolver.ResolveFileService(reference)
		}
		var data []byte
		var mimeType string
		var err error
		switch {
		case isInline:
			if len(reference) <= base64.StdEncoding.EncodedLen(mcpImageMaxBytes)+32 {
				data, _, err = chatimage.DecodeDataURI(reference)
				mimeType = mcpImageType(data)
			}
		case files != nil:
			data, mimeType, err = readMCPImage(ctx, files, reference)
		}
		if err != nil || mimeType == "" || len(data) > mcpImageMaxBytes || len(data) > maxAskReplyImageBytes-usedBytes {
			omitted++
			continue
		}
		images = append(images, askReplyImage{ContentIndex: len(result.Content), Alt: candidate.alt, MIMEType: mimeType})
		result.Content = append(result.Content, mcp.NewImageContent(base64.StdEncoding.EncodeToString(data), mimeType))
		usedBytes += len(data)
	}
	if len(images) > 0 {
		structured["images"] = images
	}
	if omitted > 0 {
		structured["images_omitted"] = omitted
	}
}
