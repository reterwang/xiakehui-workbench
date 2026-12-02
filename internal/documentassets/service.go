// Package documentassets maintains explicit document/asset relationships. All
// callers must authorize the exact knowledge base before invoking this service.
package documentassets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	filesvc "github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/contentrefs"
	"github.com/Tencent/WeKnora/internal/storageurl"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxSourceBytes = 8 * 1024 * 1024

// Service reads registered files only; it never fetches a URL from document text.
type Service struct {
	db      *gorm.DB
	catalog interfaces.ResourceCatalog
	files   interfaces.FileService
	storage interfaces.StorageBackendResolver
}

// NewService constructs the relation service without model or queue dependencies.
func NewService(db *gorm.DB, catalog interfaces.ResourceCatalog, files interfaces.FileService,
	storage interfaces.StorageBackendResolver,
) *Service {
	return &Service{db: db, catalog: catalog, files: files, storage: storage}
}

// Request bounds preview and apply to a single authorized KB and at most 50 documents.
type Request struct {
	DocumentIDs    []string            `json:"document_ids"`
	Cursor         string              `json:"cursor"`
	Limit          int                 `json:"limit"`
	UploadBatchID  string              `json:"upload_batch_id"`
	CleanStructure bool                `json:"clean_structure"`
	Assignments    map[string][]string `json:"assignments,omitempty"`
	AssetKeyword   string              `json:"asset_keyword,omitempty"`
}

// Issue explains unresolved input without inventing a relationship.
type Issue struct {
	DocumentID string `json:"document_id"`
	Reference  string `json:"reference"`
	Reason     string `json:"reason"`
}

// Report is a deterministic preview. Token changes when any proposed evidence changes.
type Report struct {
	Links      []types.DocumentAsset `json:"links"`
	Issues     []Issue               `json:"issues"`
	Documents  []string              `json:"documents"`
	NextCursor string                `json:"next_cursor,omitempty"`
	Token      string                `json:"token"`
	Applied    bool                  `json:"applied"`
	Names      map[string]string     `json:"names"`
	Unassigned []Candidate           `json:"unassigned"`
	versions   map[string]string
}

// Candidate is a file awaiting an explicit document assignment.
type Candidate struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Folder string `json:"folder"`
}

// Fingerprint binds links to source identity and version, independently of OCR progress.
func Fingerprint(k *types.Knowledge) string {
	m := k.GetMetadata()
	return digest([]string{k.ID, k.FileHash, m["source_updated_at"], m["external_id"], m["attachment_ids"]})
}

func digest(value any) string {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// IsImage treats image files as resources, including OCR-bearing image knowledge.
func IsImage(k *types.Knowledge) bool {
	switch strings.ToLower(k.FileType) {
	case "png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "tif", "tiff":
		return true
	}
	return false
}

// IsChild reports provenance, not permission. It cannot alone create a file binding.
func IsChild(k *types.Knowledge) bool { return k.GetMetadata()["attachment"] == "true" }

func (s *Service) knowledge(ctx context.Context, tenant uint64, kb string) ([]types.Knowledge, error) {
	var all []types.Knowledge
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND knowledge_base_id = ?", tenant, kb).
		Order("id").Limit(20001).Find(&all).Error
	if len(all) > 20000 {
		return nil, errors.New("asset scan exceeds 20000 items; narrow the knowledge base first")
	}
	return all, err
}

// SourceText opens a live document's own registered source under its storage owner.
func (s *Service) SourceText(ctx context.Context, k *types.Knowledge) (string, error) {
	if k.FilePath == "" || (k.FileType != "md" && k.FileType != "txt" && k.FileType != "html") {
		var chunks []types.Chunk
		if err := s.db.WithContext(ctx).
			Where("tenant_id = ? AND knowledge_id = ? AND chunk_type = ?",
				k.TenantID, k.ID, "text").Order("chunk_index").Limit(10000).Find(&chunks).Error; err != nil {
			return "", err
		}
		var body strings.Builder
		for _, c := range chunks {
			if body.Len()+len(c.Content) > maxSourceBytes {
				return "", errors.New("document exceeds asset scan budget")
			}
			body.WriteString(c.Content)
			body.WriteByte('\n')
		}
		return body.String(), nil
	}
	if s.catalog == nil {
		return "", errors.New("resource catalog unavailable")
	}
	r, err := s.catalog.Resolve(ctx, k.FilePath)
	if err != nil || r == nil || r.TenantID != k.TenantID {
		return "", errors.New("document source resource unavailable")
	}
	var bound int64
	if err := s.db.WithContext(ctx).Model(&types.ResourceBinding{}).
		Where("tenant_id = ? AND owner_type = ? AND owner_id = ? AND resource_id = ? AND relation = ?",
			k.TenantID, "knowledge", k.ID, r.ID, "source_file").Count(&bound).Error; err != nil {
		return "", err
	}
	if bound == 0 {
		return "", errors.New("document source binding unavailable")
	}
	var tenant types.Tenant
	if err := s.db.WithContext(ctx).First(&tenant, "id = ?", k.TenantID).Error; err != nil {
		return "", err
	}
	file, _, ok := filesvc.ResolveTenantFileServiceWithFallback(ctx, "document asset source", &tenant,
		r.StorageBackendID, r.Provider, storageurl.LocalStorageBaseDir(), s.storage, s.files)
	if !ok || file == nil {
		return "", errors.New("document storage unavailable")
	}
	stream, err := file.GetFile(ctx, k.FilePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = stream.Close() }()
	data, err := io.ReadAll(io.LimitReader(stream, maxSourceBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxSourceBytes || !utf8.Valid(data) {
		return "", errors.New("document is too large or not UTF-8")
	}
	return string(data), nil
}

// Excerpt supplies main-document context when retrieval matched an attachment.
// The attachment text remains separately identified as evidence in MCP output.
func (s *Service) Excerpt(ctx context.Context, k *types.Knowledge) (string, error) {
	var chunks []types.Chunk
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND knowledge_id = ? AND chunk_type = ? AND is_enabled = ?",
			k.TenantID, k.ID, "text", true).
		Order("chunk_index").Limit(3).Find(&chunks).Error; err != nil {
		return "", err
	}
	var body strings.Builder
	for _, chunk := range chunks {
		if body.Len() > 6000 {
			break
		}
		body.WriteString(chunk.Content)
		body.WriteString("\n\n")
	}
	text := []rune(body.String())
	if len(text) > 6000 {
		text = text[:6000]
	}
	return string(text), nil
}

func (s *Service) ownedResources(ctx context.Context,
	tenant uint64, ids []string,
) (map[string][]types.StoredResource, error) {
	result := map[string][]types.StoredResource{}
	if len(ids) == 0 {
		return result, nil
	}
	type row struct {
		types.StoredResource
		OwnerID  string
		Relation string
	}
	var rows []row
	err := s.db.WithContext(ctx).Unscoped().Table("resource_bindings AS b").Select("r.*, b.owner_id, b.relation").
		Joins("JOIN resources AS r ON r.id = b.resource_id AND r.tenant_id = b.tenant_id").
		Where("b.tenant_id = ? AND b.owner_type = ? AND b.owner_id IN ?"+
			" AND b.relation IN ? AND r.deleted_at IS NULL AND r.state = ?",

			tenant, "knowledge", ids, []string{"source_file", "extracted_image", "attachment"},
			"active").Find(&rows).Error
	for _, row := range rows {
		result[row.OwnerID+":"+row.Relation] = append(result[row.OwnerID+":"+row.Relation], row.StoredResource)
	}
	return result, err
}

// Preview derives candidates from exact source pairs, explicit references, or
// an explicitly selected clean directory contract. Same-name proximity is never enough.
func (s *Service) Preview(ctx context.Context, tenant uint64, kb string, req Request) (*Report, error) {
	if len(req.DocumentIDs) > 50 {
		return nil, errors.New("at most 50 documents per preview")
	}
	if len(req.Assignments) > 50 {
		return nil, errors.New("at most 50 manual document assignments per preview")
	}
	if req.Limit <= 0 {
		req.Limit = 20
	}
	if req.Limit > 50 {
		req.Limit = 50
	}
	all, err := s.knowledge(ctx, tenant, kb)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(all))
	byID := map[string]*types.Knowledge{}
	for i := range all {
		ids = append(ids, all[i].ID)
		byID[all[i].ID] = &all[i]
	}
	for _, id := range req.DocumentIDs {
		if byID[id] == nil {
			return nil, errors.New("document outside authorized knowledge base")
		}
	}
	resources, err := s.ownedResources(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	report := &Report{
		Links:  []types.DocumentAsset{},
		Issues: []Issue{}, Documents: []string{}, Names: map[string]string{}, Unassigned: []Candidate{},
	}
	assigned := map[string]bool{}
	for parent, children := range req.Assignments {
		if byID[parent] == nil || IsImage(byID[parent]) || IsChild(byID[parent]) || len(children) > 100 {
			return nil, errors.New("invalid manual assignment")
		}
		for _, child := range children {
			if _, cycle := req.Assignments[child]; cycle {
				return nil, errors.New("nested manual assignments must be confirmed separately")
			}
			assigned[child] = true
		}
	}
	selected := map[string]bool{}
	for _, id := range req.DocumentIDs {
		selected[id] = true
	}
	for i := range all {
		parent := &all[i]
		if IsImage(parent) || IsChild(parent) || assigned[parent.ID] || parent.ID <= req.Cursor {
			continue
		}
		if len(selected) > 0 && !selected[parent.ID] {
			continue
		}
		if req.UploadBatchID != "" && parent.GetMetadata()["upload_batch_id"] != req.UploadBatchID {
			continue
		}
		if len(report.Documents) == req.Limit {
			report.NextCursor = report.Documents[len(report.Documents)-1]
			break
		}
		report.Documents = append(report.Documents, parent.ID)
		report.Names[parent.ID] = parent.Title
		body, readErr := s.SourceText(ctx, parent)
		if readErr != nil {
			report.Issues = append(report.Issues, Issue{parent.ID, "", "source_unavailable"})
			continue
		}
		links, issues := derive(parent, all, resources, body, req.CleanStructure)
		prior, priorErr := s.List(ctx, parent)
		if priorErr != nil {
			return nil, priorErr
		}
		for _, link := range prior {
			if link.Basis == "manual" || link.Basis == "package" {
				links = append(links, link)
			}
		}
		for _, childID := range req.Assignments[parent.ID] {
			child := byID[childID]
			if child == nil || childID == parent.ID {
				return nil, errors.New("manual attachment outside authorized knowledge base")
			}
			owned := resources[childID+":source_file"]
			if len(owned) != 1 {
				return nil, errors.New("manual attachment source is missing or ambiguous")
			}
			r := owned[0]
			kind := "attachment"
			if IsImage(child) {
				kind = "image"
			}
			links = append(links, types.DocumentAsset{
				DocumentID: parent.ID, ResourceID: r.ID, TenantID: tenant, KnowledgeBaseID: kb,
				ChildKnowledgeID:    childID,
				Kind:                kind,
				Basis:               "manual",
				References:          types.JSON(`[]`),
				DocumentFingerprint: Fingerprint(parent), ChildFingerprint: Fingerprint(child),
			})
		}
		unique := map[string]bool{}
		dedup := links[:0]
		for _, link := range links {
			if !unique[link.ResourceID] {
				unique[link.ResourceID] = true
				dedup = append(dedup, link)
			}
		}
		links = dedup
		report.Links = append(report.Links, links...)
		report.Issues = append(report.Issues, issues...)
		for _, link := range links {
			if child := byID[link.ChildKnowledgeID]; child != nil {
				report.Names[child.ID] = child.Title
			}
		}
	}
	for i := range all {
		k := &all[i]
		if k.Type != "file" && !IsImage(k) && !IsChild(k) {
			continue
		}
		if req.UploadBatchID != "" && k.GetMetadata()["upload_batch_id"] != req.UploadBatchID {
			continue
		}
		if req.AssetKeyword != "" && !strings.Contains(strings.ToLower(k.Title), strings.ToLower(req.AssetKeyword)) {
			continue
		}
		parents, e := s.Parents(ctx, k)
		if e != nil {
			return nil, e
		}
		if len(parents) > 0 {
			continue
		}
		planned := false
		for _, link := range report.Links {
			if link.ChildKnowledgeID == k.ID {
				planned = true
				break
			}
		}
		if !planned && len(report.Unassigned) < 100 {
			report.Unassigned = append(report.Unassigned, Candidate{k.ID, k.Title, k.FolderPath})
		}
	}
	// Include the current fingerprints of every selected document, even ones without links.
	versions := map[string]string{}
	for _, id := range report.Documents {
		versions[id] = Fingerprint(byID[id])
	}
	report.versions = versions
	plan := append([]types.DocumentAsset(nil), report.Links...)
	linkVersions := make([]string, 0, len(plan))
	for i := range plan {
		plan[i].CreatedAt = time.Time{}
		linkVersions = append(linkVersions, plan[i].DocumentFingerprint+":"+plan[i].ChildFingerprint)
	}
	report.Token = digest([]any{req, plan, report.Issues, versions, linkVersions})
	return report, nil
}

func derive(parent *types.Knowledge, all []types.Knowledge, resources map[string][]types.StoredResource,
	body string, clean bool,
) ([]types.DocumentAsset, []Issue) {
	links := map[string]types.DocumentAsset{}
	issues := []Issue{}
	pm := parent.GetMetadata()
	metadata := make(map[string]map[string]string, len(all))
	available := map[string]bool{}
	for i := range all {
		m := all[i].GetMetadata()
		metadata[all[i].ID] = m
		if m["datasource_id"] == pm["datasource_id"] && m["parent_doc_id"] == pm["external_id"] {
			available[m["external_id"]] = true
		}
	}
	var declared []string
	_ = json.Unmarshal([]byte(pm["attachment_ids"]), &declared)
	declaredSet := map[string]bool{}
	for _, id := range declared {
		declaredSet[id] = true
	}
	for _, externalID := range declared {
		if !available[externalID] {
			issues = append(issues, Issue{parent.ID, externalID, "source_attachment_missing"})
		}
	}

	add := func(r types.StoredResource, child *types.Knowledge, basis, ref string) {
		link, exists := links[r.ID]
		if !exists {
			kind := "attachment"
			if strings.HasPrefix(r.MimeType, "image/") || (child != nil && IsImage(child)) {
				kind = "image"
			}
			link = types.DocumentAsset{
				DocumentID: parent.ID, ResourceID: r.ID,
				TenantID: parent.TenantID, KnowledgeBaseID: parent.KnowledgeBaseID,

				Kind: kind, Basis: basis, DocumentFingerprint: Fingerprint(parent), References: types.JSON(`[]`),
			}
			if child != nil {
				link.ChildKnowledgeID = child.ID
				link.ChildFingerprint = Fingerprint(child)
			}
		}
		if child != nil && link.ChildKnowledgeID == "" {
			link.ChildKnowledgeID = child.ID
			link.ChildFingerprint = Fingerprint(child)
		}
		if ref != "" {
			var refs []string
			_ = json.Unmarshal(link.References, &refs)
			found := false
			for _, x := range refs {
				if x == ref {
					found = true
				}
			}
			if !found {
				refs = append(refs, ref)
			}
			link.References, _ = json.Marshal(refs)
		}
		links[r.ID] = link
	}
	for _, r := range resources[parent.ID+":extracted_image"] {
		add(r, nil, "embedded", types.BuildResourcePath(r.Handle))
	}
	for _, r := range resources[parent.ID+":attachment"] {
		add(r, nil, "embedded", types.BuildResourcePath(r.Handle))
	}
	refs := contentrefs.References(body)
	singleMain := singlePrimary(parent, all)
	counts := map[string]int{}
	for _, ref := range refs {
		for i := range all {
			c := &all[i]
			if c.ID != parent.ID && exactReference(parent, c, pm, metadata[c.ID], ref) {
				counts[ref]++
			}
		}
	}
	for i := range all {
		child := &all[i]
		if child.ID == parent.ID {
			continue
		}
		cm := metadata[child.ID]
		sourcePair := pm["datasource_id"] != "" && pm["datasource_id"] == cm["datasource_id"] &&
			pm["external_id"] != "" &&
			cm["parent_doc_id"] == pm["external_id"] && declaredSet[cm["external_id"]] && cm["attachment"] == "true"
		resourceFolder := path.Join(parent.FolderPath, "图片和附件")
		insideResources := child.FolderPath == resourceFolder || strings.HasPrefix(child.FolderPath, resourceFolder+"/")
		packagePair := clean && pm["datasource_id"] == "" && cm["datasource_id"] == "" &&
			pm["upload_batch_id"] == cm["upload_batch_id"] && insideResources && singleMain
		childResources := resources[child.ID+":source_file"]
		for _, ref := range refs {
			if exactReference(parent, child, pm, cm, ref) {
				if counts[ref] > 1 {
					issues = append(issues, Issue{parent.ID, ref, "reference_ambiguous"})
					continue
				}
				if len(childResources) != 1 {
					issues = append(issues, Issue{parent.ID, ref, "resource_missing"})
					continue
				}
				// A bare Feishu token is meaningful only inside the same declared source document.
				if isBareToken(ref) && !sourcePair {
					continue
				}
				add(childResources[0], child, "reference", ref)
			}
		}
		if sourcePair || packagePair {
			for _, r := range childResources {
				basis := "source"
				if packagePair {
					basis = "package"
				}
				add(r, child, basis, "")
			}
			for _, relation := range []string{"extracted_image", "attachment"} {
				for _, r := range resources[child.ID+":"+relation] {
					add(r, child, "attachment_embedded", "")
				}
			}
		}
	}
	// Historical imports can store one image twice: its source item and the
	// copy extracted from the main Markdown. Both resolve to the same explicit
	// child identity. Keep one serving resource and merge its exact references.
	imageChildren := map[string]bool{}
	for i := range all {
		if IsImage(&all[i]) {
			imageChildren[all[i].ID] = true
		}
	}
	keys := make([]string, 0, len(links))
	for id := range links {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	byChild := map[string]string{}
	for _, id := range keys {
		link := links[id]
		childID := link.ChildKnowledgeID
		if childID == "" || !imageChildren[childID] {
			continue
		}
		previousID, exists := byChild[childID]
		if !exists {
			byChild[childID] = id
			continue
		}
		previous := links[previousID]
		keep, drop := previous, link
		extracted := link.Basis == "embedded" || link.Basis == "attachment_embedded"
		previousExtracted := previous.Basis == "embedded" || previous.Basis == "attachment_embedded"
		if extracted && !previousExtracted {
			keep, drop = link, previous
			byChild[childID] = id
		}
		var refs, additional []string
		_ = json.Unmarshal(keep.References, &refs)
		_ = json.Unmarshal(drop.References, &additional)
		seen := map[string]bool{}
		for _, ref := range refs {
			seen[ref] = true
		}
		for _, ref := range additional {
			if !seen[ref] {
				refs = append(refs, ref)
				seen[ref] = true
			}
		}
		keep.References, _ = json.Marshal(refs)
		links[keep.ResourceID] = keep
		delete(links, drop.ResourceID)
	}
	// Explicit storage handles in the body may only name already owned resources.
	for _, ref := range refs {
		matched := false
		for _, link := range links {
			var rr []string
			_ = json.Unmarshal(link.References, &rr)
			for _, r := range rr {
				if r == ref {
					matched = true
				}
			}
		}
		if !matched && (isBareToken(ref) || strings.HasPrefix(ref,
			"resource://") || (!strings.Contains(ref, "://") && !strings.HasPrefix(ref,
			"#"))) {
			issues = append(issues, Issue{parent.ID, ref, "reference_unresolved"})
		}
	}
	out := make([]types.DocumentAsset, 0, len(links))
	for _, link := range links {
		out = append(out, link)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ResourceID < out[j].ResourceID })
	return out, issues
}

func singlePrimary(parent *types.Knowledge, all []types.Knowledge) bool {
	count := 0
	for i := range all {
		k := &all[i]
		if k.FolderPath == parent.FolderPath && !IsImage(k) && !IsChild(k) {
			count++
		}
	}
	return count == 1
}

func isBareToken(ref string) bool { return len(ref) >= 15 && !strings.ContainsAny(ref, "/.:?# \\()%") }

func exactReference(parent, child *types.Knowledge, pm, cm map[string]string, ref string) bool {
	if strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "resource:") {
		return false
	}
	if pm["datasource_id"] != "" && pm["datasource_id"] == cm["datasource_id"] {
		parts := strings.Split(cm["external_id"], "#")
		if len(parts) == 3 && (ref == parts[2] || ref == "https://feishu.cn/file/"+parts[2]) {
			return true
		}
	}
	u, err := url.Parse(ref)
	if err != nil || u.IsAbs() || strings.HasPrefix(ref, "/") || strings.Contains(ref, "\\") {
		return false
	}
	decoded, err := url.PathUnescape(u.Path)
	if err != nil {
		return false
	}
	resolved := path.Clean(path.Join(parent.FolderPath, decoded))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return false
	}
	sameBatch := pm["upload_batch_id"] == cm["upload_batch_id"]
	return resolved == path.Join(child.FolderPath, child.FileName) &&
		pm["datasource_id"] == "" && cm["datasource_id"] == "" && sameBatch
}

// Apply rechecks the preview and atomically replaces derived links. It never
// changes source content, deletes source resources, or calls a model.
func (s *Service) Apply(ctx context.Context, tenant uint64, kb string, req Request, token string) (*Report, error) {
	report, err := s.Preview(ctx, tenant, kb, req)
	if err != nil {
		return nil, err
	}
	if token == "" || report.Token != token {
		return nil, errors.New("asset preview changed; preview again")
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, id := range report.Documents {
			var parent types.Knowledge
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND tenant_id = ? AND knowledge_base_id = ?",
					id, tenant, kb).First(&parent).Error; err != nil {
				return err
			}
			if Fingerprint(&parent) != report.versions[id] {
				return errors.New("document changed during asset apply")
			}
			// Failed scans leave the previous valid relationships intact.
			failed := false
			for _, issue := range report.Issues {
				if issue.DocumentID == id && issue.Reason == "source_unavailable" {
					failed = true
				}
			}
			if failed {
				continue
			}
			var old []types.DocumentAsset
			if err := tx.
				Where("document_id = ? AND tenant_id = ?", id, tenant).Find(&old).Error; err != nil {
				return err
			}
			if err := tx.
				Where("document_id = ? AND tenant_id = ?",
					id, tenant).Delete(&types.DocumentAsset{}).Error; err != nil {
				return err
			}
			for _, link := range report.Links {
				if link.DocumentID != id {
					continue
				}
				if link.DocumentFingerprint != Fingerprint(&parent) {
					return errors.New("document changed during asset apply")
				}
				if link.ChildKnowledgeID != "" {
					var child types.Knowledge
					if err := tx.
						Where("id = ? AND tenant_id = ? AND knowledge_base_id = ?",
							link.ChildKnowledgeID, tenant, kb).First(&child).Error; err != nil {
						return err
					}
					if Fingerprint(&child) != link.ChildFingerprint {
						return errors.New("attachment changed during asset apply")
					}
				}
				var resource types.StoredResource
				if err := tx.
					Where("id = ? AND tenant_id = ? AND state = ?",
						link.ResourceID, tenant, "active").First(&resource).Error; err != nil {
					return err
				}
				owner := id
				if link.ChildKnowledgeID != "" {
					owner = link.ChildKnowledgeID
				}
				var claims int64
				if err := tx.Model(&types.ResourceBinding{}).
					Where("tenant_id = ? AND owner_type = ? AND owner_id = ?"+
						" AND resource_id = ? AND relation IN ?",
						tenant,
						"knowledge",
						owner, link.ResourceID, []string{"source_file", "extracted_image", "attachment"}).
					Count(&claims).Error; err != nil {
					return err
				}
				if claims == 0 {
					return errors.New("asset ownership changed during apply")
				}
				link.CreatedAt = time.Now().UTC()
				if err := tx.Create(&link).Error; err != nil {
					return err
				}
				b := types.ResourceBinding{
					ResourceID: link.ResourceID,
					TenantID:   tenant, OwnerType: "knowledge", OwnerID: id, Relation: "document_asset",
				}
				var existing int64
				if err := tx.Model(&types.ResourceBinding{}).
					Where("tenant_id = ? AND owner_type = ? AND owner_id = ? AND resource_id = ? AND relation = ?",
						tenant, "knowledge", id, link.ResourceID, "document_asset").Count(&existing).Error; err != nil {
					return err
				}
				if existing == 0 {
					if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&b).Error; err != nil {
						return err
					}
				}
				if link.ChildKnowledgeID != "" {
					frontier := []string{link.ChildKnowledgeID}
					seen := map[string]bool{}
					for depth := 0; len(frontier) > 0; depth++ {
						if depth >= 16 {
							return errors.New("attachment nesting exceeds 16 levels")
						}
						var next []string
						for _, childID := range frontier {
							if childID == id {
								return errors.New("attachment relationship would create a cycle")
							}
							seen[childID] = true
						}
						if err := tx.Model(&types.DocumentAsset{}).
							Where("tenant_id = ? AND knowledge_base_id = ? AND document_id IN ?"+
								" AND child_knowledge_id <> ''",
								tenant, kb, frontier).Pluck("child_knowledge_id", &next).Error; err != nil {
							return err
						}
						frontier = nil
						for _, childID := range next {
							if childID == id {
								return errors.New("attachment relationship would create a cycle")
							}
							if !seen[childID] {
								frontier = append(frontier, childID)
							}
						}
					}
				}
			}
			for _, link := range old {
				keep := false
				for _, n := range report.Links {
					if n.DocumentID == id && n.ResourceID == link.ResourceID {
						keep = true
					}
				}
				if !keep {
					if err := tx.
						Where("owner_type = ? AND owner_id = ? AND tenant_id = ?"+
							" AND resource_id = ? AND relation = ?",
							"knowledge", id, tenant, link.ResourceID, "document_asset").
						Delete(&types.ResourceBinding{}).Error; err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	report.Applied = err == nil
	return report, err
}

// Refresh performs a bounded recheck for trusted ingestion, after files have been stored.
func (s *Service) Refresh(ctx context.Context, k *types.Knowledge) error {
	if s == nil || k == nil {
		return nil
	}
	if batch := k.GetMetadata()["upload_batch_id"]; batch != "" {
		// Every completed member can settle its batch. This closes the race where
		// the main Markdown parsed before the last image upload reached storage.
		req := Request{
			UploadBatchID: batch, Limit: 50,
			CleanStructure: k.GetMetadata()["asset_clean_structure"] == "true",
		}
		for {
			r, err := s.Preview(ctx, k.TenantID, k.KnowledgeBaseID, req)
			if err != nil {
				return err
			}
			if _, err = s.Apply(ctx, k.TenantID, k.KnowledgeBaseID, req, r.Token); err != nil {
				return err
			}
			if r.NextCursor == "" {
				return nil
			}
			req.Cursor = r.NextCursor
		}
	}
	if IsChild(k) && k.GetMetadata()["parent_doc_id"] != "" {
		all, err := s.knowledge(ctx, k.TenantID, k.KnowledgeBaseID)
		if err != nil {
			return err
		}
		for i := range all {
			m := all[i].GetMetadata()
			if !IsChild(&all[i]) && m["datasource_id"] == k.GetMetadata()["datasource_id"] &&
				m["external_id"] == k.GetMetadata()["parent_doc_id"] {
				return s.Refresh(ctx, &all[i])
			}
		}
	}
	if IsImage(k) || IsChild(k) {
		return nil
	}
	req := Request{DocumentIDs: []string{k.ID}, CleanStructure: k.GetMetadata()["asset_clean_structure"] == "true"}
	r, err := s.Preview(ctx, k.TenantID, k.KnowledgeBaseID, req)
	if err != nil {
		return err
	}
	_, err = s.Apply(ctx, k.TenantID, k.KnowledgeBaseID, req, r.Token)
	return err
}

// Documents lists primary documents; resources and pending source attachments
// are excluded before pagination rather than removed from an already short page.
func (s *Service) Documents(ctx context.Context,
	tenant uint64, kb, keyword string, page, size int) ([]types.Knowledge, int,
	error,
) {
	all, err := s.knowledge(ctx, tenant, kb)
	if err != nil {
		return nil, 0, err
	}
	filtered := []types.Knowledge{}
	for i := range all {
		k := &all[i]
		if IsImage(k) || IsChild(k) {
			continue
		}
		parents, e := s.Parents(ctx, k)
		if e != nil {
			return nil, 0, e
		}
		if len(parents) > 0 {
			continue
		}
		if keyword != "" && !strings.Contains(strings.ToLower(k.Title), strings.ToLower(keyword)) {
			continue
		}
		filtered = append(filtered, *k)
	}
	start := min(max(0, page-1)*size, len(filtered))
	end := min(start+size, len(filtered))
	return filtered[start:end], len(filtered), nil
}

// SearchIDs resolves the document boundary before recall and top-k truncation.
// A selected main document includes its current attachment evidence, while
// unassigned images and historical source children cannot occupy the result pool.
func (s *Service) SearchIDs(ctx context.Context, tenant uint64, kb string, selected []string) ([]string, error) {
	all, err := s.knowledge(ctx, tenant, kb)
	if err != nil {
		return nil, err
	}
	chosen := map[string]bool{}
	for _, id := range selected {
		chosen[id] = true
	}
	allowed := map[string]bool{}
	for i := range all {
		k := &all[i]
		if k.EnableStatus == "disabled" || IsImage(k) || IsChild(k) {
			continue
		}
		parents, e := s.Parents(ctx, k)
		if e != nil {
			return nil, e
		}
		if len(parents) > 0 {
			continue
		}
		if len(chosen) > 0 && !chosen[k.ID] {
			continue
		}
		allowed[k.ID] = true
		links, e := s.List(ctx, k)
		if e != nil {
			return nil, e
		}
		for _, link := range links {
			if link.ChildKnowledgeID != "" {
				allowed[link.ChildKnowledgeID] = true
			}
		}
	}
	ids := make([]string, 0, len(allowed))
	for id := range allowed {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

// List returns only relationships whose document and attachment versions remain live.
func (s *Service) List(ctx context.Context, k *types.Knowledge) ([]types.DocumentAsset, error) {
	var links []types.DocumentAsset
	err := s.db.WithContext(ctx).
		Where("document_id = ? AND tenant_id = ? AND knowledge_base_id = ?"+
			" AND document_fingerprint = ?",

			k.ID, k.TenantID, k.KnowledgeBaseID, Fingerprint(k)).Order("resource_id").Find(&links).Error
	if err != nil {
		return nil, err
	}
	out := make([]types.DocumentAsset, 0, len(links))
	for _, link := range links {
		if link.ChildKnowledgeID != "" {
			var child types.Knowledge
			if err := s.db.WithContext(ctx).
				Where("id = ? AND tenant_id = ? AND knowledge_base_id = ?",
					link.ChildKnowledgeID, k.TenantID, k.KnowledgeBaseID).First(&child).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return nil, err
			}
			if Fingerprint(&child) != link.ChildFingerprint {
				continue
			}
		}
		out = append(out, link)
	}
	return out, nil
}

// Resource returns a live resource from the exact owner tenant.
func (s *Service) Resource(ctx context.Context, tenant uint64, id string) (*types.StoredResource, error) {
	var r types.StoredResource
	err := s.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND state = ?", id, tenant, "active").First(&r).Error
	return &r, err
}

// Parents maps a child hit to authorized, current main documents in the same KB.
func (s *Service) Parents(ctx context.Context, k *types.Knowledge) ([]types.Knowledge, error) {
	var rows []types.DocumentAsset
	if err := s.db.WithContext(ctx).
		Where("child_knowledge_id = ? AND tenant_id = ?"+
			" AND knowledge_base_id = ? AND child_fingerprint = ?",

			k.ID, k.TenantID, k.KnowledgeBaseID, Fingerprint(k)).Order("document_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := []types.Knowledge{}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.DocumentID] {
			continue
		}
		var p types.Knowledge
		if err := s.db.WithContext(ctx).
			Where("id = ? AND tenant_id = ? AND knowledge_base_id = ?",
				r.DocumentID, k.TenantID, k.KnowledgeBaseID).First(&p).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, err
		}
		if Fingerprint(&p) == r.DocumentFingerprint {
			out = append(out, p)
			seen[p.ID] = true
		}
	}
	return out, nil
}

// String returns a concise count for operation records.
func (r *Report) String() string {
	return fmt.Sprintf("documents=%d links=%d unresolved=%d", len(r.Documents), len(r.Links), len(r.Issues))
}
