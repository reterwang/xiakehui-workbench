package langfuse

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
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
	base := strings.TrimRight(strings.TrimSpace(m.cfg.Host), "/")
	uiBaseURL := base
	if base != "" {
		if projectID := m.resolveProjectID(); projectID != "" {
			uiBaseURL = base + "/project/" + url.PathEscape(projectID)
		}
	}
	return StatusInfo{
		Enabled:   true,
		UIBaseURL: uiBaseURL,
	}
}

// TraceURL returns a deep link to a Langfuse trace, or empty when disabled.
// When a project ID is known it builds the Langfuse v4 URL
// ({Host}/project/{projectID}/traces/{traceID}); otherwise it falls back to
// the legacy {Host}/trace/{traceID} format without blocking.
func (m *Manager) TraceURL(traceID string) string {
	traceID = strings.TrimSpace(traceID)
	if !m.Enabled() || traceID == "" {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(m.cfg.Host), "/")
	if base == "" {
		return ""
	}
	escapedTraceID := url.PathEscape(traceID)
	if projectID := m.resolveProjectID(); projectID != "" {
		return base + "/project/" + url.PathEscape(projectID) + "/traces/" + escapedTraceID
	}
	return base + "/trace/" + escapedTraceID
}

func (m *Manager) resolveProjectID() string {
	if !m.Enabled() {
		return ""
	}
	m.projectMu.RLock()
	id := m.projectID
	m.projectMu.RUnlock()
	if id != "" {
		return id
	}
	m.triggerProjectDiscoveryAsync()
	return ""
}

func (m *Manager) triggerProjectDiscoveryAsync() {
	if !m.Enabled() || m.cfg.testExporter != nil {
		return
	}
	m.projectMu.Lock()
	if m.projectID != "" || m.projectFetchInFlight {
		m.projectMu.Unlock()
		return
	}
	cooldown := m.projectRetryCooldown
	if cooldown <= 0 {
		cooldown = defaultProjectDiscoveryCooldown
	}
	if !m.projectLastAttempt.IsZero() && time.Since(m.projectLastAttempt) < cooldown {
		m.projectMu.Unlock()
		return
	}
	timeout := m.projectDiscoveryTimeout
	if timeout <= 0 {
		timeout = defaultProjectDiscoveryTimeout
	}
	if m.cfg.RequestTimeout > 0 && m.cfg.RequestTimeout < timeout {
		timeout = m.cfg.RequestTimeout
	}
	m.projectFetchInFlight = true
	parentCtx := m.bgCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	m.projectMu.Unlock()

	go m.discoverProjectID(parentCtx, timeout)
}

func (m *Manager) discoverProjectID(parentCtx context.Context, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	id, err := m.fetchProjectID(ctx)

	m.projectMu.Lock()
	m.projectFetchInFlight = false
	m.projectLastAttempt = time.Now()
	if err == nil && id != "" && m.projectID == "" {
		m.projectID = id
	}
	m.projectMu.Unlock()

	if err != nil {
		if parentCtx.Err() == nil && !m.closed.Load() {
			logger.Warnf(
				context.Background(),
				"[Langfuse] project discovery failed (will fallback to legacy URLs): %v",
				err,
			)
		}
		return
	}
	if id != "" {
		logger.Infof(context.Background(), "[Langfuse] discovered project_id=%s", id)
	}
}

func (m *Manager) fetchProjectID(ctx context.Context) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(m.cfg.Host), "/")
	if base == "" {
		return "", fmt.Errorf("langfuse: host is empty")
	}
	endpoint := base + "/api/public/projects"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("langfuse: build projects request: %w", err)
	}
	creds := m.cfg.PublicKey + ":" + m.cfg.SecretKey
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(creds)))

	resp, err := (&http.Client{}).Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("langfuse: get projects failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf(
			"langfuse: get projects returned HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(snippet)),
		)
	}

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", fmt.Errorf("langfuse: decode projects response: %w", err)
	}
	if len(payload.Data) == 0 {
		return "", fmt.Errorf("langfuse: projects response contained no project id")
	}
	id := strings.TrimSpace(payload.Data[0].ID)
	if id == "" {
		return "", fmt.Errorf("langfuse: projects response contained no project id")
	}
	return id, nil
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
