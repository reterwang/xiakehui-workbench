package userauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
)

var consentScopePattern = regexp.MustCompile(`^[A-Za-z0-9_:.-]{1,180}$`)

func (s *Service) consentScopes(
	ctx context.Context, tenantID uint64, userID string, app App, requested []string,
) ([]string, error) {
	all := append(strings.Fields(scopes), requested...)
	if row, err := s.load(s.db.WithContext(ctx), tenantID, userID, app); err == nil {
		all = append(all, strings.Fields(row.GrantedScopes)...)
	} else if !errors.Is(err, datasource.ErrFeishuUserReauthorization) {
		return nil, err
	}
	return normalizeConsentScopes(all)
}

func normalizeConsentScopes(all []string) ([]string, error) {
	if len(all) > 4096 {
		return nil, errors.New("飞书授权范围过多，请联系应用管理员")
	}
	for _, scope := range all {
		if !consentScopePattern.MatchString(scope) {
			return nil, errors.New("无效的飞书授权范围")
		}
	}
	unique := make([]string, 0, len(all))
	seen := make(map[string]bool, len(all))
	for _, scope := range all {
		if !seen[scope] {
			unique = append(unique, scope)
			seen[scope] = true
		}
	}
	return unique, nil
}

// AvailableUserScopes inspects only the configured application. Application credentials
// are used for its permission metadata, never to execute a member's business operation.
func (s *Service) AvailableUserScopes(ctx context.Context, app App) ([]string, error) {
	if s == nil || !app.valid() {
		return nil, datasource.ErrFeishuOAuthUnavailable
	}
	var credentials struct {
		Code  int    `json:"code"`
		Token string `json:"tenant_access_token"`
	}
	body, _ := json.Marshal(map[string]string{"app_id": app.ID, "app_secret": app.Secret})
	status, err := s.requestBody(ctx, http.MethodPost,
		"https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(body),
		"application/json", App{}, "", &credentials)
	if err != nil || status != http.StatusOK || credentials.Code != 0 || credentials.Token == "" {
		return nil, errors.New("无法读取统一飞书应用权限，请联系管理员检查应用配置")
	}
	var info struct {
		Code int `json:"code"`
		Data struct {
			App struct {
				Scopes []struct {
					Scope      string   `json:"scope"`
					TokenTypes []string `json:"token_types"`
				} `json:"scopes"`
			} `json:"app"`
		} `json:"data"`
	}
	status, err = s.request(ctx, http.MethodGet,
		"https://open.feishu.cn/open-apis/application/v6/applications/"+url.PathEscape(app.ID)+"?lang=zh_cn",
		nil, App{}, credentials.Token, &info)
	if err != nil || status != http.StatusOK || info.Code != 0 {
		return nil, errors.New("无法读取统一飞书应用的用户权限，请联系管理员检查应用权限")
	}
	result := []string{"offline_access"}
	for _, item := range info.Data.App.Scopes {
		if consentScopePattern.MatchString(item.Scope) && slices.Contains(item.TokenTypes, "user") {
			result = append(result, item.Scope)
		}
	}
	if len(result) == 1 {
		return nil, errors.New("统一飞书应用尚未开放用户身份权限")
	}
	return result, nil
}

// Disconnect removes usable local credentials while retaining the verified account
// identity so reauthorization cannot silently replace a data source's owner.
func (s *Service) Disconnect(ctx context.Context, tenantID uint64, userID string, app App) error {
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return err
	}
	s.pendingMu.Lock()
	owner := attemptOwner{tenantID, userID}
	delete(s.pending, owner)
	for id, request := range s.documentRequests {
		if request.owner == owner {
			delete(s.documentRequests, id)
		}
	}
	s.pendingMu.Unlock()
	if s.db.Name() == "sqlite" {
		s.sqliteWrite.Lock()
		defer s.sqliteWrite.Unlock()
	}
	row, err := s.load(s.db.WithContext(ctx), tenantID, userID, app)
	if errors.Is(err, datasource.ErrFeishuUserReauthorization) {
		return nil
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return s.db.WithContext(ctx).Model(&row).Updates(map[string]any{
		"access_token": "", "refresh_token": "", "access_expires_at": now, "refresh_expires_at": now,
	}).Error
}
