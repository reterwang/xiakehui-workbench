package mcpserver

import (
	"context"
	"encoding/xml"
	"regexp"
	"slices"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

var askCitationTag = regexp.MustCompile(`<kb\s+[^<>]*/>`)

type askCitation struct {
	ChunkID string `xml:"chunk_id,attr"`
	KBID    string `xml:"kb_id,attr"`
}

func askCitations(answer string) []askCitation {
	var citations []askCitation
	for _, tag := range askCitationTag.FindAllString(answer, -1) {
		var cite askCitation
		if xml.Unmarshal([]byte(tag), &cite) == nil && cite.ChunkID != "" {
			citations = append(citations, cite)
		}
	}
	return citations
}

func (s *Server) resolveAskEvidence(ctx context.Context, answer string, kbIDs []string,
	retrieved []*types.SearchResult,
) []*types.SearchResult {
	citations := askCitations(answer)
	ep, err := endpointFromContext(ctx)
	if err != nil || len(citations) == 0 || s.chunkService == nil || s.kbService == nil || s.knowledgeService == nil {
		return nil
	}
	chunkIDs := make([]string, 0, len(citations))
	seenIDs := make(map[string]bool, len(citations))
	for _, cite := range citations {
		if !seenIDs[cite.ChunkID] {
			chunkIDs = append(chunkIDs, cite.ChunkID)
			seenIDs[cite.ChunkID] = true
		}
	}
	chunks, err := s.chunkService.GetRepository().ListChunksByIDOnly(ctx, chunkIDs)
	if err != nil {
		logger.Warnf(ctx, "[mcpserver] failed to load ask citation chunks: %v", err)
		return nil
	}
	byID := make(map[string]*types.Chunk, len(chunks))
	for _, chunk := range chunks {
		if chunk != nil && chunk.IsEnabled && chunk.KnowledgeID != "" &&
			ep.AllowsKnowledgeBase(chunk.KnowledgeBaseID) && (len(kbIDs) == 0 || slices.Contains(kbIDs, chunk.KnowledgeBaseID)) {
			byID[chunk.ID] = chunk
		}
	}
	searchResults := make(map[string]*types.SearchResult, len(retrieved))
	for _, result := range retrieved {
		if result != nil {
			searchResults[result.ID] = result
		}
	}
	checkedKBs := make(map[string]*types.KnowledgeBase)
	checkedDocs := make(map[string]*types.Knowledge)
	seen := make(map[string]bool)
	var evidence []*types.SearchResult
	for _, cite := range citations {
		chunk := byID[cite.ChunkID]
		if chunk == nil || seen[chunk.ID] || (cite.KBID != "" && cite.KBID != chunk.KnowledgeBaseID) {
			continue
		}
		kb, ok := checkedKBs[chunk.KnowledgeBaseID]
		if !ok {
			kb, _ = s.authorizedKnowledgeBase(ctx, chunk.KnowledgeBaseID, types.OrgRoleViewer)
			checkedKBs[chunk.KnowledgeBaseID] = kb
		}
		if kb == nil || kb.TenantID != chunk.TenantID {
			continue
		}
		doc, ok := checkedDocs[chunk.KnowledgeID]
		if !ok {
			doc, _ = s.knowledgeService.GetKnowledgeByIDOnly(ctx, chunk.KnowledgeID)
			checkedDocs[chunk.KnowledgeID] = doc
		}
		if doc == nil || doc.TenantID != kb.TenantID || doc.KnowledgeBaseID != kb.ID ||
			doc.EnableStatus == "disabled" || doc.ParseStatus == types.ParseStatusDeleting {
			continue
		}
		body := askEvidenceBody(chunk)
		if strings.TrimSpace(body) == "" {
			continue
		}
		seen[chunk.ID] = true
		result := &types.SearchResult{
			ID: chunk.ID, KnowledgeID: doc.ID, KnowledgeBaseID: kb.ID,
			KnowledgeTitle: doc.Title, KnowledgeFilename: doc.FileName,
			Content: body, ChunkType: chunk.ChunkType, ChunkIndex: chunk.ChunkIndex, ImageInfo: chunk.ImageInfo,
		}
		if result.KnowledgeTitle == "" {
			result.KnowledgeTitle = doc.FileName
		}
		if retrieved := searchResults[chunk.ID]; retrieved != nil && retrieved.KnowledgeID == doc.ID {
			result.Score = retrieved.Score
		}
		evidence = append(evidence, result)
	}
	return evidence
}

func askEvidenceBody(chunk *types.Chunk) string {
	if chunk.ChunkType != types.ChunkTypeFAQ {
		return chunk.Content
	}
	meta, err := chunk.FAQMetadata()
	if err != nil || meta == nil || len(meta.Answers) == 0 {
		return ""
	}
	return "Q: " + meta.StandardQuestion + "\nAnswer:\n" + strings.Join(meta.Answers, "\n")
}
