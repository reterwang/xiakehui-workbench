package zloop

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"
)

var (
	historyOriginPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	historyHandlePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

// HistoryFilter defines the date range and optional search and pagination inputs.
type HistoryFilter struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Keyword string    `json:"keyword,omitempty"`
	Cursor  string    `json:"cursor,omitempty"`
}

// HistoryCandidate is adapter metadata for a personal Zloop session.
type HistoryCandidate struct {
	Handle    string    `json:"handle"`
	Origin    string    `json:"origin"`
	Title     string    `json:"title"`
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Valid reports whether the candidate has a usable origin and update time.
func (candidate HistoryCandidate) Valid() bool {
	return historyOriginPattern.MatchString(candidate.Origin) && !candidate.UpdatedAt.IsZero()
}

// ValidHistoryHandle checks the format of an opaque history selection.
func ValidHistoryHandle(handle string) bool {
	return historyHandlePattern.MatchString(handle)
}

// HistoryList is a page of Zloop candidates without transcript content.
type HistoryList struct {
	Items      []HistoryCandidate `json:"items"`
	NextCursor string             `json:"next_cursor"`
}

// HistoryMessage is a visible user or assistant message from Zloop.
type HistoryMessage struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// HistoryPage contains a bounded page of visible Zloop messages.
type HistoryPage struct {
	Messages   []HistoryMessage `json:"messages"`
	NextOffset *int             `json:"next_offset"`
}

// ListHistory enumerates candidates for the actor's personal binding.
func (client *Client) ListHistory(ctx context.Context, actor Actor, filters HistoryFilter) (HistoryList, error) {
	var page HistoryList
	err := client.importRequest(ctx, actor, "/v1/history/list", "history_list", filters, &page)
	if err == nil && (page.Items == nil || len(page.Items) > 10 || len(page.NextCursor) > 8192 ||
		(page.NextCursor != "" && page.NextCursor == filters.Cursor)) {
		err = &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return page, err
}

// ResolveHistory resolves metadata for a candidate the actor can still import.
func (client *Client) ResolveHistory(ctx context.Context, actor Actor, handle string) (HistoryCandidate, error) {
	var candidate HistoryCandidate
	err := client.importRequest(ctx, actor, "/v1/history/resolve", "history_resolve",
		map[string]string{"handle": handle}, &candidate)
	return candidate, err
}

// ReadHistory fetches visible messages for a confirmed selection.
func (client *Client) ReadHistory(ctx context.Context, actor Actor, handle string, offset int) (HistoryPage, error) {
	var page HistoryPage
	err := client.importRequest(ctx, actor, "/v1/history/messages", "history_messages", struct {
		Handle string `json:"handle"`
		Offset int    `json:"offset"`
	}{handle, offset}, &page)
	if err == nil && (page.Messages == nil || len(page.Messages) > 25) {
		err = &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return page, err
}

func (client *Client) importRequest(
	ctx context.Context, actor Actor, path, operation string, arguments, target any,
) error {
	body, err := json.Marshal(arguments)
	if err != nil {
		return &Failure{Code: "INVALID_ARGUMENTS"}
	}
	reply, err := client.send(ctx, actor, http.MethodPost, path, operation, body, nil)
	if err != nil {
		return err
	}
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error adapterError    `json:"error"`
	}
	if json.Unmarshal(reply.Body, &envelope) != nil {
		return &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	if reply.Status != http.StatusOK {
		return &Failure{Code: errorCode(envelope.Error)}
	}
	if len(envelope.Data) == 0 || envelope.Data[0] != '{' || json.Unmarshal(envelope.Data, target) != nil {
		return &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return nil
}
