package langfuse

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// StatusInfo exposes non-secret Langfuse integration status for the frontend.
type StatusInfo struct {
	Enabled   bool   `json:"enabled"`
	UIBaseURL string `json:"ui_base_url,omitempty"`
}

// ScoreRequest mirrors Langfuse's POST /api/public/scores payload.
type ScoreRequest struct {
	TraceID       string  `json:"traceId"`
	ObservationID string  `json:"observationId,omitempty"`
	Name          string  `json:"name"`
	Value         float64 `json:"value,omitempty"`
	StringValue   string  `json:"stringValue,omitempty"`
	DataType      string  `json:"dataType,omitempty"` // NUMERIC | BOOLEAN | CATEGORICAL
	Comment       string  `json:"comment,omitempty"`
}

// Status returns whether Langfuse export is active and its sanitized UI base URL.
func (m *Manager) Status() StatusInfo {
	if !m.Enabled() {
		return StatusInfo{Enabled: false}
	}
	return StatusInfo{
		Enabled:   true,
		UIBaseURL: strings.TrimRight(strings.TrimSpace(m.cfg.Host), "/"),
	}
}

// TraceURL returns a deep link to a Langfuse trace, or empty when disabled.
func (m *Manager) TraceURL(traceID string) string {
	traceID = strings.TrimSpace(traceID)
	if !m.Enabled() || traceID == "" {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(m.cfg.Host), "/")
	if base == "" {
		return ""
	}
	return base + "/trace/" + traceID
}

// CreateScore submits an evaluation score to Langfuse's public API.
// When Langfuse is disabled it is a cheap no-op returning nil.
func (m *Manager) CreateScore(ctx context.Context, req ScoreRequest) error {
	if !m.Enabled() {
		return nil
	}
	if strings.TrimSpace(req.TraceID) == "" || strings.TrimSpace(req.Name) == "" {
		return fmt.Errorf("langfuse: traceId and name are required to create a score")
	}
	dataType := req.DataType
	if dataType == "" {
		dataType = "NUMERIC"
	}

	payload := map[string]interface{}{
		"traceId":  req.TraceID,
		"name":     req.Name,
		"dataType": dataType,
	}
	if req.ObservationID != "" {
		payload["observationId"] = req.ObservationID
	}
	if req.Comment != "" {
		payload["comment"] = req.Comment
	}
	if dataType == "CATEGORICAL" {
		payload["value"] = req.StringValue
	} else {
		payload["value"] = req.Value
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("langfuse: marshal score request: %w", err)
	}

	timeout := m.cfg.RequestTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	endpoint := strings.TrimRight(strings.TrimSpace(m.cfg.Host), "/") + "/api/public/scores"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("langfuse: build score request: %w", err)
	}
	creds := m.cfg.PublicKey + ":" + m.cfg.SecretKey
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(creds)))

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("langfuse: post score failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf(
			"langfuse: post score returned HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(snippet)),
		)
	}
	return nil
}
