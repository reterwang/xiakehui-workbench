package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func sessionManagementScope(ctx context.Context) (uint64, string, error) {
	caller, ok := types.PrincipalFromContext(ctx)
	tenantID, _ := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 || caller.Type != types.PrincipalWebUser || types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb {
		return 0, "", apperrors.NewForbiddenError("only signed-in users can manage their web conversations")
	}
	return tenantID, caller.ID, nil
}

func (s *sessionService) SetSessionArchived(ctx context.Context, sessionID string, archived bool) (*time.Time, error) {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.sessionRepo.SetArchived(ctx, tenantID, ownerID, sessionID, archived)
}

func (s *sessionService) MoveSessionToFolder(ctx context.Context, sessionID, folderID string) error {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return err
	}
	return s.sessionRepo.MoveToFolder(ctx, tenantID, ownerID, sessionID, folderID)
}

func (s *sessionService) ListSessionFolders(ctx context.Context) ([]types.SessionFolder, error) {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.sessionRepo.ListFolders(ctx, tenantID, ownerID)
}

func (s *sessionService) CreateSessionFolder(ctx context.Context, name string) (*types.SessionFolder, error) {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return nil, err
	}
	name, err = normalizeSessionFolderName(name)
	if err != nil {
		return nil, err
	}
	folder := &types.SessionFolder{ID: uuid.NewString(), TenantID: tenantID, UserID: ownerID, Name: name}
	if err := sessionFolderNameConflict(s.sessionRepo.CreateFolder(ctx, folder)); err != nil {
		return nil, err
	}
	return folder, nil
}

func (s *sessionService) RenameSessionFolder(ctx context.Context, folderID, name string) error {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return err
	}
	name, err = normalizeSessionFolderName(name)
	if err != nil {
		return err
	}
	return sessionFolderNameConflict(s.sessionRepo.RenameFolder(ctx, tenantID, ownerID, folderID, name))
}

func (s *sessionService) SetSessionFolderState(ctx context.Context, folderID string, pinned, archived *bool) (*types.SessionFolder, error) {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return nil, err
	}
	if pinned == nil && archived == nil {
		return nil, apperrors.NewBadRequestError("pinned or archived is required")
	}
	return s.sessionRepo.SetFolderState(ctx, tenantID, ownerID, folderID, pinned, archived)
}

func (s *sessionService) DeleteSessionFolder(ctx context.Context, folderID string) error {
	tenantID, ownerID, err := sessionManagementScope(ctx)
	if err != nil {
		return err
	}
	return s.sessionRepo.DeleteFolder(ctx, tenantID, ownerID, folderID)
}

func normalizeSessionFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", apperrors.NewBadRequestError("session folder name must contain 1 to 80 characters")
	}
	return name, nil
}

func sessionFolderNameConflict(err error) error {
	if isUniqueViolation(err) {
		return apperrors.NewConflictError("a session folder with that name already exists")
	}
	return err
}

func sessionMatchExcerpt(content, keyword string) string {
	if content == "" {
		return ""
	}
	const maxLength = 120
	text := []rune(strings.Join(strings.Fields(content), " "))
	if len(text) <= maxLength {
		return string(text)
	}
	start := 0
	match := strings.Join(strings.Fields(keyword), " ")
	lower := strings.ToLower(string(text))
	if offset := strings.Index(lower, strings.ToLower(match)); offset >= 0 {
		start = max(0, utf8.RuneCountInString(lower[:offset])-30)
	}
	end := min(start+maxLength, len(text))
	excerpt := string(text[start:end])
	if start > 0 {
		excerpt = "…" + excerpt
	}
	if end < len(text) {
		excerpt += "…"
	}
	return excerpt
}
