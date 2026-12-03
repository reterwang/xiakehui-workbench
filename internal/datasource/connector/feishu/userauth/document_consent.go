package userauth

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

//go:embed document_scopes.json
var documentPermissionTemplate []byte

// DocumentPermissionTemplate is the official CLI document-domain user scope import template.
func DocumentPermissionTemplate() json.RawMessage { return slices.Clone(documentPermissionTemplate) }

func documentScopes() []string {
	var template struct {
		Scopes struct {
			User []string `json:"user"`
		} `json:"scopes"`
	}
	if err := json.Unmarshal(documentPermissionTemplate, &template); err != nil {
		panic("invalid embedded document permission template")
	}
	return template.Scopes.User
}

// IsDocumentScope reports whether the scope belongs to a document capability.
func IsDocumentScope(scope string) bool {
	prefix, _, _ := strings.Cut(scope, ":")
	return consentScopePattern.MatchString(scope) && (scope == "search:docs:read" || slices.Contains([]string{
		"docx", "docs", "drive", "wiki", "board", "sheets", "base", "bitable", "slides", "space",
		"markdown", "mindnote", "mindnotes",
	}, prefix))
}

func (s *Service) documentConsentScopes(ctx context.Context, app App) ([]string, error) {
	available, err := s.AvailableUserScopes(ctx, app)
	if err != nil {
		return nil, err
	}
	requested := []string{"offline_access"}
	for _, scope := range available {
		if IsDocumentScope(scope) {
			requested = append(requested, scope)
		}
	}
	if len(requested) == 1 {
		return nil, errors.New("统一应用尚未开放文档用户权限，请联系应用管理员")
	}
	return normalizeConsentScopes(requested)
}

// StartDocuments requests every currently enabled document user scope in a single device consent.
func (s *Service) StartDocuments(
	ctx context.Context, tenantID uint64, userID string, app App,
) (DeviceChallenge, error) {
	requested, err := s.documentConsentScopes(ctx, app)
	if err != nil {
		return DeviceChallenge{}, err
	}
	return s.startWithScopes(ctx, tenantID, userID, app, requested, consentExact)
}

// StartBrowserDocuments is the same document-only policy for deployments using browser consent.
func (s *Service) StartBrowserDocuments(
	ctx context.Context, tenantID uint64, userID, origin string,
) (BrowserChallenge, string, error) {
	app, ok := s.PlatformApp()
	if !ok {
		return BrowserChallenge{}, "", errors.New("统一飞书应用尚未配置")
	}
	requested, err := s.documentConsentScopes(ctx, app)
	if err != nil {
		return BrowserChallenge{}, "", err
	}
	return s.startBrowserWithScopes(ctx, tenantID, userID, origin, requested, consentExact)
}

// DocumentStatus distinguishes account binding, enabled scopes and complete document consent.
// Data source status keeps its original meaning so existing read-only grants remain usable.
type DocumentStatus struct {
	Status
	AvailableUserScopes      []string `json:"available_user_scopes,omitempty"`
	RequiredScopes           []string `json:"required_scopes"`
	MissingScopes            []string `json:"missing_scopes"`
	ApplicationMissingScopes []string `json:"application_missing_scopes"`
	AuthorizationComplete    bool     `json:"authorization_complete"`
	ScopeCheckError          string   `json:"scope_check_error,omitempty"`
}

// DocumentStatus checks the grant and application separately against the document user scope catalog.
// Empty scopes on legacy grants mean unverified coverage, never complete document authorization.
func (s *Service) DocumentStatus(
	ctx context.Context, tenantID uint64, userID string, app App,
) (DocumentStatus, error) {
	status, err := s.Status(ctx, tenantID, userID, app)
	result := DocumentStatus{
		Status: status, RequiredScopes: documentScopes(), MissingScopes: []string{},
		ApplicationMissingScopes: []string{},
	}
	if err != nil || !status.Enabled {
		return result, err
	}
	available, err := s.AvailableUserScopes(ctx, app)
	if err != nil {
		result.ScopeCheckError = err.Error()
		return result, nil
	}
	available = slices.DeleteFunc(available, func(scope string) bool { return scope == "offline_access" })
	result.AvailableUserScopes = available
	for _, scope := range available {
		// A valid renewable grant already establishes offline consent; providers may omit it in token.scope.
		if !IsDocumentScope(scope) || slices.Contains(result.RequiredScopes, scope) {
			continue
		}
		result.RequiredScopes = append(result.RequiredScopes, scope)
	}
	for _, scope := range result.RequiredScopes {
		if !slices.Contains(available, scope) {
			result.ApplicationMissingScopes = append(result.ApplicationMissingScopes, scope)
		} else if !status.Authorized || !slices.Contains(status.Scopes, scope) {
			result.MissingScopes = append(result.MissingScopes, scope)
		}
	}
	result.AuthorizationComplete = status.Authorized && len(result.MissingScopes) == 0 &&
		len(result.ApplicationMissingScopes) == 0
	return result, nil
}
