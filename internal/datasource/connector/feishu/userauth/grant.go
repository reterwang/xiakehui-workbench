package userauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type grant struct {
	TenantID          uint64 `gorm:"primaryKey;autoIncrement:false"`
	UserID            string `gorm:"primaryKey"`
	ClientID          string `gorm:"primaryKey"`
	ClientFingerprint string `json:"-"`
	Revision          string `json:"-" gorm:"not null;default:''"`
	TenantKey         string
	OpenID            string
	AccountName       string
	GrantedScopes     string `gorm:"not null;default:''"`
	AccessToken       string `json:"-"`
	RefreshToken      string `json:"-"`
	AccessExpiresAt   time.Time
	RefreshExpiresAt  time.Time
}

func (grant) TableName() string { return "feishu_wiki_oauth_grants" }

// Status describes whether the selected app has a usable grant for the workspace member.
type Status struct {
	Enabled     bool     `json:"enabled"`
	Authorized  bool     `json:"authorized"`
	AccountName string   `json:"account_name,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
}

func (s *Service) saveGrant(ctx context.Context, row grant, tokens oauthTokens) error {
	if err := row.setTokens(tokens); err != nil {
		return err
	}
	if s.db.Name() == "sqlite" {
		s.sqliteWrite.Lock()
		defer s.sqliteWrite.Unlock()
	}
	row.Revision = uuid.NewString()
	result := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "user_id"}, {Name: "client_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"client_fingerprint", "account_name", "access_token", "refresh_token",
			"access_expires_at", "refresh_expires_at", "granted_scopes",
		}),
		Where: clause.Where{Exprs: []clause.Expression{gorm.Expr(
			"feishu_wiki_oauth_grants.open_id = excluded.open_id AND " +
				"feishu_wiki_oauth_grants.tenant_key = excluded.tenant_key",
		)}},
	}).Create(&row)
	if result.Error != nil {
		return errors.New("无法保存飞书账号授权，请联系管理员")
	}
	if result.RowsAffected != 1 {
		return errors.New("请使用此前绑定的飞书账号重新授权")
	}
	return nil
}

func (s *Service) saveExpandedGrant(ctx context.Context, row grant, app App, tokens oauthTokens) error {
	if s.db.Name() == "sqlite" {
		s.sqliteWrite.Lock()
		defer s.sqliteWrite.Unlock()
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		previous, err := s.load(tx.Clauses(clause.Locking{Strength: "UPDATE"}), row.TenantID, row.UserID, app)
		if err != nil || !time.Now().Before(previous.RefreshExpiresAt) || previous.GrantedScopes == "" {
			return errors.New("原飞书授权已失效或未核验，请在连接页更新授权")
		}
		if previous.OpenID != row.OpenID || previous.TenantKey != row.TenantKey {
			return errors.New("请使用此前绑定的飞书账号重新授权")
		}
		if validateTokensFor(tokens, false, strings.Fields(previous.GrantedScopes)) != nil {
			return errors.New("飞书返回的授权未保留原有权限，原连接未更改")
		}
		previous.AccountName = row.AccountName
		if err := previous.setTokens(tokens); err != nil {
			return err
		}
		return tx.Save(&previous).Error
	})
}

func (s *Service) savePersonalGrant(ctx context.Context, row grant, tokens oauthTokens, allowUnverified bool) error {
	if err := row.setTokens(tokens); err != nil {
		return err
	}
	if s.db.Name() == "sqlite" {
		s.sqliteWrite.Lock()
		defer s.sqliteWrite.Unlock()
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var previous grant
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"tenant_id = ? AND user_id = ? AND client_id = ?", row.TenantID, row.UserID, row.ClientID,
		).Take(&previous).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row.Revision = uuid.NewString()
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
			if result.Error != nil || result.RowsAffected != 1 {
				return errors.New("无法保存飞书授权，请刷新连接后重试")
			}
			return nil
		}
		if err != nil {
			return errors.New("无法核验原飞书授权，请联系管理员")
		}
		if previous.OpenID != row.OpenID || previous.TenantKey != row.TenantKey {
			return errors.New("请使用此前绑定的飞书账号重新授权")
		}
		if previous.ClientFingerprint == row.ClientFingerprint && time.Now().Before(previous.RefreshExpiresAt) {
			previousScopes := strings.Fields(previous.GrantedScopes)
			if !allowUnverified && !hasVerifiedScopes(previousScopes) {
				return errUnverifiedPersonalGrant
			}
			if validateTokensFor(tokens, false, previousScopes) != nil {
				return errors.New("飞书返回的授权未保留原有权限，原连接未更改")
			}
		}
		result := tx.Model(&previous).Select("client_fingerprint", "account_name", "granted_scopes", "access_token",
			"refresh_token", "access_expires_at", "refresh_expires_at").Updates(row)
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("无法保存飞书授权，请刷新连接后重试")
		}
		return nil
	})
}

func (row *grant) setTokens(tokens oauthTokens) error {
	key := utils.GetAESKey()
	if key == nil || strings.HasPrefix(tokens.AccessToken, utils.EncPrefix) ||
		strings.HasPrefix(tokens.RefreshToken, utils.EncPrefix) {
		return datasource.ErrFeishuOAuthUnavailable
	}
	var err error
	row.AccessToken, err = utils.EncryptAESGCM(tokens.AccessToken, key)
	if err != nil {
		return err
	}
	row.RefreshToken, err = utils.EncryptAESGCM(tokens.RefreshToken, key)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	row.AccessExpiresAt = now.Add(time.Duration(tokens.ExpiresIn) * time.Second)
	row.RefreshExpiresAt = now.Add(time.Duration(tokens.RefreshExpiresIn) * time.Second)
	if tokens.Scope != "" {
		row.GrantedScopes = tokens.Scope
	}
	return nil
}

// Status reads the current grant status without returning any credentials.
func (s *Service) Status(ctx context.Context, tenantID uint64, userID string, app App) (Status, error) {
	status := Status{Enabled: s.Enabled()}
	if !status.Enabled {
		return status, nil
	}
	row, err := s.load(s.db.WithContext(ctx), tenantID, userID, app)
	if errors.Is(err, datasource.ErrFeishuUserReauthorization) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	status.AccountName = row.AccountName
	status.Scopes = strings.Fields(row.GrantedScopes)
	status.Authorized = time.Now().Before(row.RefreshExpiresAt)
	return status, nil
}

// AccessToken returns a usable token, refreshing expired or rejected credentials when possible.
func (s *Service) AccessToken(
	ctx context.Context, tenantID uint64, userID string, app App, rejected string,
) (string, time.Time, error) {
	return s.accessToken(ctx, tenantID, userID, app, rejected, nil)
}

// GrantRevision identifies the binding across token refreshes and scope changes.
func (s *Service) GrantRevision(ctx context.Context, tenantID uint64, userID string, app App) (string, error) {
	if !s.Enabled() {
		return "", datasource.ErrFeishuOAuthUnavailable
	}
	row, err := s.load(s.db.WithContext(ctx), tenantID, userID, app)
	return row.Revision, err
}

// AccessTokenForRevision keeps a verified data source on its original binding.
func (s *Service) AccessTokenForRevision(
	ctx context.Context, tenantID uint64, userID string, app App, rejected, revision string,
) (string, time.Time, error) {
	return s.accessToken(ctx, tenantID, userID, app, rejected, &revision)
}

func (s *Service) accessToken(
	ctx context.Context, tenantID uint64, userID string, app App, rejected string, revision *string,
) (string, time.Time, error) {
	if !s.Enabled() {
		return "", time.Time{}, datasource.ErrFeishuOAuthUnavailable
	}
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return "", time.Time{}, err
	}
	row, err := s.load(s.db.WithContext(ctx), tenantID, userID, app)
	if revision != nil && errors.Is(err, datasource.ErrFeishuUserReauthorization) {
		return "", time.Time{}, datasource.ErrFeishuDataSourceRevalidation
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if revision != nil && row.Revision != *revision {
		return "", time.Time{}, datasource.ErrFeishuDataSourceRevalidation
	}
	if token, err := row.reusableToken(rejected); err != nil || token != "" {
		return token, row.AccessExpiresAt, err
	}
	if s.db.Name() == "sqlite" {
		s.sqliteWrite.Lock()
		defer s.sqliteWrite.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return "", time.Time{}, err
	}
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 18*time.Second)
	defer cancel()
	var token string
	var authorizationErr error
	err = s.db.WithContext(refreshCtx).Transaction(func(tx *gorm.DB) error {
		var err error
		row, err = s.load(tx.Clauses(clause.Locking{Strength: "UPDATE"}), tenantID, userID, app)
		if revision != nil && errors.Is(err, datasource.ErrFeishuUserReauthorization) {
			return datasource.ErrFeishuDataSourceRevalidation
		}
		if err != nil {
			return err
		}
		if revision != nil && row.Revision != *revision {
			return datasource.ErrFeishuDataSourceRevalidation
		}
		if token, err = row.reusableToken(rejected); err != nil || token != "" {
			return err
		}
		if !time.Now().Before(row.RefreshExpiresAt) {
			return datasource.ErrFeishuUserReauthorization
		}
		refreshToken, err := utils.DecryptStoredSecret(row.RefreshToken)
		if err != nil {
			return datasource.ErrFeishuOAuthUnavailable
		}
		params := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}}
		tokens, status, err := s.exchange(refreshCtx, app, params)
		if err != nil || status == http.StatusTooManyRequests || status >= 500 {
			return errors.New("飞书授权服务暂时不可用，请稍后重试")
		}
		if tokens.Error == "invalid_grant" || tokens.Error == "invalid_client" || tokens.Error == "access_denied" ||
			slices.Contains([]int{20008, 20009, 20010, 20026, 20037, 20064, 20066, 20068, 20069, 20073}, tokens.Code) ||
			(status == http.StatusOK && tokens.Code == 0 && tokens.Error == "" &&
				validateTokensFor(tokens, true, strings.Fields(row.GrantedScopes)) != nil) {
			authorizationErr = datasource.ErrFeishuUserReauthorization
			now := time.Now().UTC()
			return tx.Model(&row).Updates(map[string]any{"refresh_expires_at": now, "access_expires_at": now}).Error
		}
		if status != http.StatusOK || tokens.Code != 0 || tokens.Error != "" {
			return providerFailure(tokens.providerError, "续期飞书授权")
		}
		if err := row.setTokens(tokens); err != nil {
			return err
		}
		token = tokens.AccessToken
		return tx.Save(&row).Error
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, row.AccessExpiresAt, authorizationErr
}

func (s *Service) checkMember(ctx context.Context, tenantID uint64, userID string) error {
	if userID == "" || tenantID == 0 {
		return datasource.ErrFeishuUserReauthorization
	}
	var count int64
	err := s.db.WithContext(ctx).Model(&types.TenantMember{}).
		Joins("JOIN users ON users.id = tenant_members.user_id AND users.is_active = ? AND users.deleted_at IS NULL",
			true).
		Where("tenant_members.tenant_id = ? AND tenant_members.user_id = ? AND tenant_members.status = ?",
			tenantID, userID, types.TenantMemberStatusActive).
		Count(&count).Error
	if err == nil && count == 0 {
		return datasource.ErrFeishuUserReauthorization
	}
	return err
}

func (s *Service) load(db *gorm.DB, tenantID uint64, userID string, app App) (grant, error) {
	var row grant
	err := db.Where("tenant_id = ? AND user_id = ? AND client_id = ? AND client_fingerprint = ?",
		tenantID, userID, app.ID, app.fingerprint()).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && app.browser && row.TenantKey != s.browser.tenantKey) {
		return row, datasource.ErrFeishuUserReauthorization
	}
	return row, err
}

func (row grant) reusableToken(rejected string) (string, error) {
	if time.Until(row.AccessExpiresAt) <= time.Minute {
		return "", nil
	}
	token, err := utils.DecryptStoredSecret(row.AccessToken)
	if err != nil {
		return "", datasource.ErrFeishuOAuthUnavailable
	}
	if token == rejected {
		return "", nil
	}
	return token, nil
}
