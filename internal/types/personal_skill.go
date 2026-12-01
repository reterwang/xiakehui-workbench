package types

// PersonalSkillRequest addresses platform skills by stable catalog identity.
type PersonalSkillRequest struct {
	Action       string            `json:"action,omitempty"`
	SkillID      string            `json:"skill_id,omitempty"`
	BaseRevision int64             `json:"base_revision,omitempty"`
	PreviewID    string            `json:"preview_id,omitempty"`
	Path         string            `json:"path,omitempty"`
	Keyword      string            `json:"keyword,omitempty"`
	SkillMD      string            `json:"skill_md,omitempty"`
	Files        map[string]string `json:"files,omitempty"`
}

// PersonalSkillResult distinguishes platform drafts from verified publications.
type PersonalSkillResult struct {
	Target       string         `json:"target"`
	Status       string         `json:"status"`
	SkillID      string         `json:"skill_id,omitempty"`
	Name         string         `json:"name,omitempty"`
	Revision     int64          `json:"revision,omitempty"`
	BaseRevision int64          `json:"base_revision,omitempty"`
	PreviewID    string         `json:"preview_id,omitempty"`
	Version      string         `json:"version,omitempty"`
	Verified     bool           `json:"verified"`
	Data         map[string]any `json:"data,omitempty"`
}
