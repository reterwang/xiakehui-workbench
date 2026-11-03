// Package production implements source-preserving semantic knowledge production.
// It deliberately does not publish knowledge or generate Wiki pages.
package production

import "time"

const TaskType = "production:process"
const ProtocolVersion = "production.v1"
const PolicyVersion = "blocks.v1"

type Document struct {
	LibraryID     string    `json:"library_id" gorm:"size:36;index"`
	Status        string    `json:"status" gorm:"->;-:migration"`
	ID            string    `json:"id" gorm:"primaryKey;size:36"`
	TenantID      uint64    `json:"-" gorm:"index"`
	OwnerID       string    `json:"-" gorm:"size:64"`
	Title         string    `json:"title"`
	Body          string    `json:"body" gorm:"type:text"`
	SourceURL     string    `json:"source_url"`
	SourceID      string    `json:"source_id"`
	SourceVersion string    `json:"source_version"`
	SourcePath    string    `json:"source_path"`
	DocumentType  string    `json:"document_type"`
	Domain        string    `json:"domain"`
	Scenario      string    `json:"scenario"`
	DocumentTime  string    `json:"document_time"`
	Hash          string    `json:"hash"`
	CreatedAt     time.Time `json:"created_at"`
}

func (Document) TableName() string { return "production_documents" }

type Tag struct {
	ID          string    `json:"id" gorm:"primaryKey;size:36"`
	TenantID    uint64    `json:"-" gorm:"uniqueIndex:production_tag_key"`
	Key         string    `json:"key" gorm:"size:64;uniqueIndex:production_tag_key"`
	Name        string    `json:"name"`
	Definition  string    `json:"definition" gorm:"type:text"`
	Example     string    `json:"example" gorm:"type:text"`
	Status      string    `json:"status"`
	Reason      string    `json:"reason" gorm:"type:text"`
	RunID       string    `json:"run_id"`
	UnitID      string    `json:"unit_id"`
	Evidence    string    `json:"evidence" gorm:"type:text"`
	SourceTitle string    `json:"source_title"`
	Reviewer    string    `json:"reviewer"`
	ReviewNote  string    `json:"review_note"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (Tag) TableName() string { return "production_tags" }

type Run struct {
	ID             string    `json:"id" gorm:"primaryKey;size:36"`
	TenantID       uint64    `json:"-" gorm:"index"`
	OwnerID        string    `json:"-"`
	DocumentID     string    `json:"document_id" gorm:"index"`
	ModelID        string    `json:"model_id"`
	Status         string    `json:"status"`
	Error          string    `json:"error"`
	Progress       int       `json:"progress"`
	Dictionary     string    `json:"-" gorm:"type:text"`
	DictionaryHash string    `json:"dictionary_hash"`
	Result         string    `json:"-" gorm:"type:text"`
	Edits          string    `json:"-" gorm:"type:text"`
	Revision       int       `json:"revision"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (Run) TableName() string { return "production_runs" }

type Edit struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	RunID     string    `json:"run_id" gorm:"index"`
	Actor     string    `json:"actor"`
	Revision  int       `json:"revision"`
	Units     string    `json:"units_json" gorm:"type:text"`
	CreatedAt time.Time `json:"created_at"`
}

func (Edit) TableName() string { return "production_edits" }

// Byte offsets refer to the immutable UTF-8 input, never to model-generated text.
type Block struct {
	ID      int    `json:"id"`
	Start   int    `json:"start_byte"`
	End     int    `json:"end_byte"`
	Chapter string `json:"chapter"`
	Text    string `json:"text"`
}
type Candidate struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
	Reason     string `json:"reason"`
}
type Unit struct {
	ID         string      `json:"id"`
	Start      int         `json:"start_block"`
	End        int         `json:"end_block"`
	Tags       []string    `json:"tags"`
	Candidates []Candidate `json:"candidates"`
}
type Detail struct {
	Document   Document `json:"document"`
	Blocks     []Block  `json:"blocks"`
	Runs       []Run    `json:"runs"`
	Units      []Unit   `json:"units"`
	Dictionary []Tag    `json:"dictionary"`
	Edits      []Edit   `json:"edits"`
}
