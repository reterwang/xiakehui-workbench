package types

import "time"

type SessionTranscriptMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type SessionTranscript struct {
	Title    string                     `json:"title"`
	Messages []SessionTranscriptMessage `json:"messages"`
}

type SessionShareInfo struct {
	ID        string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	CreatedAt time.Time `json:"created_at"`
}

type SessionShare struct {
	SessionShareInfo
	SessionID string            `json:"-" gorm:"type:varchar(36);uniqueIndex"`
	OwnerID   string            `json:"-" gorm:"type:varchar(512)"`
	Snapshot  SessionTranscript `json:"-" gorm:"serializer:json;type:text"`
}

type SessionLink struct {
	Kind string `json:"kind" binding:"required,oneof=private share"`
	ID   string `json:"id" binding:"required,uuid4"`
}
