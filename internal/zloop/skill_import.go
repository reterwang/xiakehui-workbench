package zloop

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	skillArchivePath  = "/v1/skills/archive"
	maxCandidatesPage = 10
)

// Skill import limits must match deploy/zloop-adapter/base/zloop_adapter/skill_import.py.
const (
	MaxSkillBundleBytes  = 32 << 20
	MaxSkillBundleFiles  = 1024
	MaxSkillArchiveBytes = 37 << 20 // Includes ZIP headers and paths.
)

// MaxSkillPage bounds the upstream search for a personal Skill.
const MaxSkillPage = 100

// SkillFilter selects a page of the caller's published Skills.
type SkillFilter struct {
	Page    int    `json:"page"`
	Keyword string `json:"keyword,omitempty"`
}

// SkillCandidate identifies an importable version from the caller's catalog.
type SkillCandidate struct {
	Handle      string `json:"handle,omitempty"`
	Origin      string `json:"origin"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     int    `json:"version"`
	Source      string `json:"source,omitempty"`
	ReferenceID string `json:"reference_id,omitempty"`
}

// Remote reports whether the selected skill is owned by another Zloop user.
func (candidate SkillCandidate) Remote() bool {
	return candidate.Source == "shared" || candidate.Source == "plaza"
}

func (candidate SkillCandidate) ValidReference() bool {
	id, err := uuid.Parse(candidate.ReferenceID)
	return candidate.Remote() && err == nil && id.String() == candidate.ReferenceID
}

// Valid checks the metadata required to create a local Skill reference.
func (candidate SkillCandidate) Valid() bool {
	return (candidate.Source == "" || candidate.Source == "mine" || candidate.Remote()) &&
		historyOriginPattern.MatchString(candidate.Origin) && candidate.Version > 0 && candidate.Version < 1<<31 &&
		candidate.Name != "" && strings.TrimSpace(candidate.Name) == candidate.Name &&
		utf8.RuneCountInString(candidate.Name) <= 255 && strings.IndexFunc(candidate.Name, unicode.IsControl) == -1 &&
		utf8.RuneCountInString(candidate.Description) <= 1024 && !strings.ContainsRune(candidate.Description, 0)
}

// SkillList contains a page of import candidates and its continuation.
type SkillList struct {
	Items    []SkillCandidate `json:"items"`
	NextPage int              `json:"next_page"`
}

// ListSkills searches the caller's published Zloop Skills.
func (client *Client) ListSkills(ctx context.Context, actor Actor, filter SkillFilter) (SkillList, error) {
	var list SkillList
	err := client.importRequest(ctx, actor, "/v1/skills/list", "skill_list", filter, &list)
	pageLimit := maxCandidatesPage
	if filter.Keyword == "" {
		pageLimit *= 2 // Each of the owned and shared catalogs contributes up to one page.
	}
	if err == nil && (list.Items == nil || len(list.Items) > pageLimit ||
		(list.NextPage != 0 && (list.NextPage != filter.Page+1 || list.NextPage > MaxSkillPage))) {
		err = &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return list, err
}

// ResolveSkill resolves a signed candidate handle to its selected version.
func (client *Client) ResolveSkill(ctx context.Context, actor Actor, handle string) (SkillCandidate, error) {
	var candidate SkillCandidate
	err := client.importRequest(ctx, actor, "/v1/skills/resolve", "skill_resolve",
		map[string]string{"handle": handle}, &candidate)
	return candidate, err
}

// ReadSkillArchive reads the bounded package for the caller's selected version.
func (client *Client) ReadSkillArchive(ctx context.Context, actor Actor, handle string) ([]byte, error) {
	var bundle struct {
		Archive []byte `json:"archive"`
	}
	err := client.importRequest(ctx, actor, skillArchivePath, "skill_archive",
		map[string]string{"handle": handle}, &bundle)
	if err == nil && (len(bundle.Archive) == 0 || len(bundle.Archive) > MaxSkillArchiveBytes) {
		err = &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return bundle.Archive, err
}
