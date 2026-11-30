package types

import "time"

// TypeKnowledgeRetryFailed identifies an independent failed-step recovery.
const TypeKnowledgeRetryFailed = "knowledge:retry_failed"

// ProcessingStep is a safe projection of a persisted processing span.
type ProcessingStep struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	Retryable bool      `json:"retryable"`
	Recovered bool      `json:"recovered"`
	UpdatedAt time.Time `json:"updated_at"`
	Retried   int       `json:"retried"`
	MaxRetry  int       `json:"max_retry"`
	AutoRetry bool      `json:"auto_retry"`
}

// KnowledgeProcessingTask describes one document, including optional failed work.
type KnowledgeProcessingTask struct {
	ID               string           `json:"id"`
	Title            string           `json:"title"`
	Source           string           `json:"source"`
	Batch            string           `json:"batch"`
	BatchLabel       string           `json:"batch_label"`
	State            string           `json:"state"`
	ParseStatus      string           `json:"parse_status"`
	Attempt          int              `json:"attempt"`
	FailedSteps      int              `json:"failed_steps"`
	RetryableSteps   int              `json:"retryable_steps"`
	RetryCount       int              `json:"retry_count"`
	Steps            []ProcessingStep `json:"steps"`
	HistoryAvailable bool             `json:"history_available"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

// KnowledgeProcessingPage is a filtered page with status counts and import batch selectors.
type KnowledgeProcessingPage struct {
	Tasks    []KnowledgeProcessingTask `json:"tasks"`
	Total    int64                     `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"page_size"`
	Counts   map[string]int64          `json:"counts"`
	Batches  map[string]string         `json:"batches"`
}

// KnowledgeRetryPayload binds recovery to one document source and processing attempt.
type KnowledgeRetryPayload struct {
	TenantID        uint64 `json:"tenant_id"`
	KnowledgeBaseID string `json:"knowledge_base_id"`
	KnowledgeID     string `json:"knowledge_id"`
	SpanID          string `json:"span_id"`
	Attempt         int    `json:"attempt"`
	SourceHash      string `json:"source_hash"`
}
