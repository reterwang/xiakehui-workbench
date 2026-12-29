package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxImportPages    = 40
	maxImportMessages = 1000
	maxImportBytes    = 2 << 20
)

type zloopHistorySource interface {
	ListHistory(context.Context, zloop.Actor, zloop.HistoryFilter) (zloop.HistoryList, error)
	ResolveHistory(context.Context, zloop.Actor, string) (zloop.HistoryCandidate, error)
	ReadHistory(context.Context, zloop.Actor, string, int) (zloop.HistoryPage, error)
}

type zloopHistoryHandler struct {
	db     *gorm.DB
	source zloopHistorySource
}

func registerZloopHistoryRoutes(routes *gin.RouterGroup, db *gorm.DB, client *zloop.Client) {
	history := zloopHistoryHandler{db: db, source: client}
	registerHistory := func(path string, operation func(*gin.Context, zloop.Actor)) {
		routes.POST(path, func(request *gin.Context) {
			request.Header("Cache-Control", "no-store")
			actor, allowed := client.Actor(request.Request.Context(), db)
			if !allowed {
				writeZloopImportError(request, &zloop.Failure{Code: "FORBIDDEN"})
				return
			}
			operation(request, actor)
		})
	}
	registerHistory("/history/candidates", history.list)
	registerHistory("/history/import", history.importSession)
}

func decodeZloopImportBody(request *gin.Context, target any) bool {
	if request.Request.URL.RawQuery != "" || request.Request.Body == nil {
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(request.Writer, request.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(any)) == io.EOF
}

func (history zloopHistoryHandler) list(request *gin.Context, actor zloop.Actor) {
	var filters zloop.HistoryFilter
	if !decodeZloopImportBody(request, &filters) || filters.From.IsZero() || filters.To.IsZero() ||
		!filters.To.After(filters.From) || filters.To.Sub(filters.From) > 90*24*time.Hour ||
		utf8.RuneCountInString(filters.Keyword) > 100 || utf8.RuneCountInString(filters.Cursor) > 2048 ||
		strings.IndexFunc(filters.Keyword, unicode.IsControl) != -1 ||
		strings.IndexFunc(filters.Cursor, unicode.IsControl) != -1 {
		writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ARGUMENTS"})
		return
	}
	filters.Keyword = strings.TrimSpace(filters.Keyword)
	ctx := request.Request.Context()
	list, err := history.source.ListHistory(ctx, actor, filters)
	if err != nil {
		writeZloopImportError(request, err)
		return
	}
	type item struct {
		Key       string    `json:"key"`
		Handle    string    `json:"handle"`
		Title     string    `json:"title"`
		Source    string    `json:"source"`
		UpdatedAt time.Time `json:"updated_at"`
		Imported  bool      `json:"imported"`
	}
	ids := make([]string, 0, len(list.Items))
	items := make([]item, 0, len(list.Items))
	for _, candidate := range list.Items {
		if !candidate.Valid() || !zloop.ValidHistoryHandle(candidate.Handle) {
			writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"})
			return
		}
		id := zloopSessionID(actor, candidate.Origin)
		ids = append(ids, id)
		items = append(items, item{
			Key: id, Handle: candidate.Handle, Title: candidate.Title,
			Source: candidate.Source, UpdatedAt: candidate.UpdatedAt,
		})
	}
	existing, err := repository.ExistingPersonalSessionIDs(ctx, history.db, actor.WorkspaceID, actor.UserID, ids)
	if err != nil {
		writeZloopImportError(request, err)
		return
	}
	for index := range items {
		items[index].Imported = slices.Contains(existing, items[index].Key)
	}
	request.JSON(http.StatusOK, gin.H{"data": gin.H{"items": items, "next_cursor": list.NextCursor}})
}

func (history zloopHistoryHandler) importSession(request *gin.Context, actor zloop.Actor) {
	var selection struct {
		Handle string `json:"handle"`
	}
	if !decodeZloopImportBody(request, &selection) || !zloop.ValidHistoryHandle(selection.Handle) {
		writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ARGUMENTS"})
		return
	}
	ctx, cancel := context.WithTimeout(request.Request.Context(), 75*time.Second)
	defer cancel()
	id, created, err := history.importHistory(ctx, actor, selection.Handle)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = &zloop.Failure{Code: "UPSTREAM_TIMEOUT"}
		}
		writeZloopImportError(request, err)
		return
	}
	status := "skipped"
	if created {
		status = "success"
	}
	request.JSON(http.StatusOK, gin.H{"data": gin.H{"status": status, "session_id": id}})
}

func zloopSessionID(actor zloop.Actor, origin string) string {
	name := fmt.Appendf(nil, "weknora/zloop/history/%d/%s/%s", actor.WorkspaceID, actor.UserID, origin)
	return uuid.NewSHA1(uuid.NameSpaceOID, name).String()
}

func (history zloopHistoryHandler) importHistory(
	ctx context.Context, actor zloop.Actor, handle string,
) (string, bool, error) {
	candidate, err := history.source.ResolveHistory(ctx, actor, handle)
	if err != nil {
		return "", false, err
	}
	if !candidate.Valid() {
		return "", false, &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	id := zloopSessionID(actor, candidate.Origin)
	existing, err := repository.ExistingPersonalSessionIDs(
		ctx, history.db, actor.WorkspaceID, actor.UserID, []string{id},
	)
	if err != nil || len(existing) != 0 {
		return id, false, err
	}
	messages, err := history.readTranscript(ctx, actor, id, handle)
	if err != nil {
		return "", false, err
	}
	title := []rune(strings.ReplaceAll(strings.TrimSpace(candidate.Title), "\x00", ""))
	if len(title) == 0 {
		title = []rune("Zloop")
	}
	session := types.Session{
		ID: id, Title: string(title[:min(len(title), 255)]), TenantID: actor.WorkspaceID, UserID: actor.UserID,
		OwnerAuthSource: types.AuthSourceWeb, CreatedAt: messages[0].CreatedAt, UpdatedAt: candidate.UpdatedAt.UTC(),
	}
	if last := messages[len(messages)-1].CreatedAt; last.After(session.UpdatedAt) {
		session.UpdatedAt = last
	}
	created, err := repository.CreateImportedSession(ctx, history.db, &session, messages)
	return id, created, err
}

func (history zloopHistoryHandler) readTranscript(
	ctx context.Context, actor zloop.Actor, sessionID, handle string,
) ([]types.Message, error) {
	var messages []types.Message
	var last time.Time
	var hasUser bool
	var requestID string
	size, offset := 0, 0
	prefix := uuid.NewString()[:32]
	for range maxImportPages {
		page, err := history.source.ReadHistory(ctx, actor, handle, offset)
		if err != nil {
			return nil, err
		}
		for _, message := range page.Messages {
			if (message.Role != "user" && message.Role != "assistant") || message.CreatedAt.IsZero() ||
				message.CreatedAt.Before(last) || strings.TrimSpace(message.Content) == "" ||
				strings.ContainsRune(message.Content, 0) {
				return nil, &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"}
			}
			size += len(message.Content)
			if size > maxImportBytes || len(messages) >= maxImportMessages {
				return nil, &zloop.Failure{Code: "HISTORY_TOO_LARGE"}
			}
			hasUser = hasUser || message.Role == "user"
			if requestID == "" || message.Role == "user" {
				requestID = uuid.NewString()
			}
			last = message.CreatedAt.UTC()
			messages = append(messages, types.Message{
				ID: fmt.Sprintf("%s%04x", prefix, len(messages)), SessionID: sessionID, RequestID: requestID,
				Role: message.Role, Content: message.Content, CreatedAt: last, UpdatedAt: last,
				Channel: "web", IsCompleted: true,
			})
		}
		if page.NextOffset == nil {
			if !hasUser {
				return nil, &zloop.Failure{Code: "HISTORY_EMPTY"}
			}
			return messages, nil
		}
		if *page.NextOffset <= offset || *page.NextOffset > 20000 {
			return nil, &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"}
		}
		offset = *page.NextOffset
	}
	return nil, &zloop.Failure{Code: "HISTORY_TOO_LARGE"}
}

func writeZloopImportError(request *gin.Context, err error) {
	status, code := http.StatusInternalServerError, "IMPORT_FAILED"
	var failure *zloop.Failure
	if errors.As(err, &failure) {
		code = failure.Code
		switch code {
		case "INVALID_ARGUMENTS":
			status = http.StatusBadRequest
		case "FORBIDDEN", "WORKSPACE_DISABLED", "SKILL_FORBIDDEN":
			status = http.StatusForbidden
		case "AUTH_REQUIRED", "REAUTH_REQUIRED", "IDENTITY_MISMATCH", "STALE_BINDING",
			"BINDING_REVOKED", "INVALID_HANDLE", "SKILL_NAME_CONFLICT":
			status = http.StatusConflict
		case "HISTORY_EMPTY", "HISTORY_TOO_LARGE", "OUTPUT_TOO_LARGE", "SKILL_BUNDLE_INVALID":
			status = http.StatusUnprocessableEntity
		case "HISTORY_UNAVAILABLE", "SKILL_IMPORT_UNAVAILABLE":
			status = http.StatusServiceUnavailable
		case "UPSTREAM_TIMEOUT":
			status = http.StatusGatewayTimeout
		default:
			status = http.StatusBadGateway
		}
	}
	request.JSON(status, gin.H{"error": gin.H{"code": code}})
}
