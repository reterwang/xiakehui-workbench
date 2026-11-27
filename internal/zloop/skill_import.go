package zloop

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	skillArchivePath  = "/v1/skills/archive"
	maxSkillArchive   = 9 << 20
	MaxSkillPage      = 100
	maxCandidatesPage = 10
)

type SkillFilter struct {
	Page    int    `json:"page"`
	Keyword string `json:"keyword,omitempty"`
}

type SkillCandidate struct {
	Handle      string `json:"handle,omitempty"`
	Origin      string `json:"origin"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     int    `json:"version"`
}

func (candidate SkillCandidate) Valid() bool {
	return historyOriginPattern.MatchString(candidate.Origin) && candidate.Version > 0 && candidate.Version < 1<<31 &&
		candidate.Name != "" && strings.TrimSpace(candidate.Name) == candidate.Name &&
		utf8.RuneCountInString(candidate.Name) <= 255 && strings.IndexFunc(candidate.Name, unicode.IsControl) == -1 &&
		utf8.RuneCountInString(candidate.Description) <= 1024 && !strings.ContainsRune(candidate.Description, 0)
}

type SkillList struct {
	Items    []SkillCandidate `json:"items"`
	NextPage int              `json:"next_page"`
}

func (client *Client) ListSkills(ctx context.Context, actor Actor, filter SkillFilter) (SkillList, error) {
	var list SkillList
	err := client.importRequest(ctx, actor, "/v1/skills/list", "skill_list", filter, &list)
	if err == nil && (list.Items == nil || len(list.Items) > maxCandidatesPage ||
		(list.NextPage != 0 && (list.NextPage != filter.Page+1 || list.NextPage > MaxSkillPage))) {
		err = &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return list, err
}

func (client *Client) ResolveSkill(ctx context.Context, actor Actor, handle string) (SkillCandidate, error) {
	var candidate SkillCandidate
	err := client.importRequest(ctx, actor, "/v1/skills/resolve", "skill_resolve",
		map[string]string{"handle": handle}, &candidate)
	return candidate, err
}

func (client *Client) ReadSkillArchive(ctx context.Context, actor Actor, handle string) ([]byte, error) {
	var bundle struct {
		Archive []byte `json:"archive"`
	}
	err := client.importRequest(ctx, actor, skillArchivePath, "skill_archive",
		map[string]string{"handle": handle}, &bundle)
	if err == nil && (len(bundle.Archive) == 0 || len(bundle.Archive) > maxSkillArchive) {
		err = &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return bundle.Archive, err
}
