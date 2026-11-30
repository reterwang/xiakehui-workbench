package im

import (
	"context"
	"errors"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

var errMappedIMSessionGone = errors.New("mapped IM session is missing or deleted")

func (s *Service) activeIMSessionMapping(ctx context.Context, mapping *ChannelSession) *gorm.DB {
	return s.db.WithContext(ctx).Model(&ChannelSession{}).
		Where("id = ? AND session_id = ? AND tenant_id = ?", mapping.ID, mapping.SessionID, mapping.TenantID).
		Where("im_channel_id = ? AND agent_id = ? AND status = 'active'", mapping.IMChannelID, mapping.AgentID)
}

func (s *Service) loadMappedIMSession(ctx context.Context, mapping *ChannelSession) (*types.Session, error) {
	session, err := s.sessionService.GetSession(ctx, mapping.SessionID)
	if !isSessionNotFound(err) {
		return session, err
	}

	ownerID := types.SessionOwnerIDFromContext(ctx)
	tenantID, _ := types.TenantIDFromContext(ctx)
	authSource := types.PrincipalAuthSourceFromContext(ctx)
	if tenantID != mapping.TenantID || ownerID == "" || authSource != types.AuthSourceIM {
		return nil, err
	}
	var stored types.Session
	lookup := s.db.WithContext(ctx).Unscoped().Select("tenant_id", "user_id", "owner_auth_source", "deleted_at").
		Take(&stored, "id = ?", mapping.SessionID)
	if errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
		return nil, errMappedIMSessionGone
	}
	if lookup.Error != nil {
		return nil, fmt.Errorf("check mapped IM session: %w", lookup.Error)
	}
	if stored.TenantID != mapping.TenantID {
		return nil, err
	}
	if stored.DeletedAt.Valid {
		return nil, errMappedIMSessionGone
	}
	switch {
	case stored.UserID != "" && stored.UserID != ownerID:
		return nil, err
	case stored.UserID == "":
		if stored.OwnerAuthSource != "" && stored.OwnerAuthSource != types.AuthSourceUnknown {
			return nil, err
		}
		claim := s.db.WithContext(ctx).Model(&types.Session{}).
			Where("id = ? AND tenant_id = ?", mapping.SessionID, mapping.TenantID).
			Where("user_id IS NULL OR user_id = ''").
			Where("owner_auth_source IN ?", []string{"", types.AuthSourceUnknown}).
			Where("EXISTS (?)", s.activeIMSessionMapping(ctx, mapping).Select("1")).
			UpdateColumns(map[string]any{"user_id": ownerID, "owner_auth_source": types.AuthSourceIM})
		if claim.Error != nil {
			return nil, fmt.Errorf("bind legacy IM session: %w", claim.Error)
		}
		if claim.RowsAffected > 0 {
			return s.sessionService.GetSession(ctx, mapping.SessionID)
		}
	}

	mappingErr := s.activeIMSessionMapping(ctx, mapping).Select("id").Take(&ChannelSession{}).Error
	if mappingErr != nil {
		return nil, fmt.Errorf("check active IM session mapping: %w", mappingErr)
	}
	return s.sessionService.GetSession(ctx, mapping.SessionID)
}

func (s *Service) retireMissingIMSessionMapping(ctx context.Context, mapping *ChannelSession) error {
	liveSession := s.db.WithContext(ctx).Model(&types.Session{}).Select("1").Where("id = ?", mapping.SessionID)
	return s.activeIMSessionMapping(ctx, mapping).Where("NOT EXISTS (?)", liveSession).Delete(&ChannelSession{}).Error
}
