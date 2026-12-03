package userauth

import (
	"context"
	"errors"
	"slices"
)

const browserPersonalScopeLimit = 50

// ConsentChallenge carries the device or browser consent flow selected by the app.
type ConsentChallenge struct {
	Device   *DeviceChallenge
	Browser  *BrowserChallenge
	Verifier string
}

// StartPersonalConsent requests all enabled user scopes or only explicitly selected additions.
func (s *Service) StartPersonalConsent(
	ctx context.Context, tenantID uint64, userID, origin, mode string, selected []string,
) (ConsentChallenge, error) {
	app, ok := s.DefaultApp()
	if !ok {
		return ConsentChallenge{}, errors.New("统一飞书应用尚未配置")
	}
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return ConsentChallenge{}, err
	}
	var policy consentMode
	switch {
	case mode == "" && selected == nil:
		requested, err := s.documentConsentScopes(ctx, app)
		if err != nil {
			return ConsentChallenge{}, err
		}
		return s.startConsent(ctx, tenantID, userID, app, origin, requested, consentPersonalAll)
	case mode == "all" && len(selected) == 0:
		policy = consentPersonalAll
	case mode == "selected" && len(selected) > 0:
		policy = consentPersonalSelected
	default:
		return ConsentChallenge{}, errors.New("请选择全部授权或勾选需要授权的权限")
	}
	available, err := s.AvailableUserScopes(ctx, app)
	if err != nil {
		return ConsentChallenge{}, err
	}
	requested := available
	var granted []string
	if policy == consentPersonalSelected || app.browser {
		current, err := s.Status(ctx, tenantID, userID, app)
		if err != nil {
			return ConsentChallenge{}, err
		}
		if current.Authorized {
			granted = current.Scopes
			if policy == consentPersonalSelected && !hasVerifiedScopes(granted) {
				return ConsentChallenge{}, errUnverifiedPersonalGrant
			}
		}
	}
	if policy == consentPersonalSelected {
		allowed := make(map[string]bool, len(available))
		for _, scope := range available {
			allowed[scope] = scope != "offline_access"
		}
		for _, scope := range granted {
			delete(allowed, scope)
		}
		for _, scope := range selected {
			if !allowed[scope] {
				return ConsentChallenge{}, errors.New("所选权限已授权或尚未开通，请刷新权限列表")
			}
		}
		requested = append([]string{"offline_access"}, selected...)
	}
	if !app.browser {
		return s.startConsent(ctx, tenantID, userID, app, origin, requested, policy)
	}
	requested, err = normalizeConsentScopes(requested)
	if err != nil {
		return ConsentChallenge{}, err
	}
	if policy == consentPersonalAll && hasVerifiedScopes(granted) {
		remaining := slices.DeleteFunc(slices.Clone(requested), func(scope string) bool {
			return scope != "offline_access" && slices.Contains(granted, scope)
		})
		if len(remaining) > 1 {
			requested = remaining
		}
	}
	var remaining []string
	if len(requested) > browserPersonalScopeLimit {
		remaining = requested[browserPersonalScopeLimit:]
		requested = requested[:browserPersonalScopeLimit]
	}
	challenge, startErr := s.startConsent(ctx, tenantID, userID, app, origin, requested, policy)
	if startErr == nil {
		challenge.Browser.RemainingScopes = remaining
	}
	return challenge, startErr
}

var errUnverifiedPersonalGrant = errors.New("原飞书权限尚未核验，请先使用「授权全部权限」更新连接")

func hasVerifiedScopes(scopes []string) bool {
	return slices.ContainsFunc(scopes, func(scope string) bool {
		return scope != "offline_access" && consentScopePattern.MatchString(scope)
	})
}

func (s *Service) startConsent(
	ctx context.Context, tenantID uint64, userID string, app App, origin string, requested []string, mode consentMode,
) (ConsentChallenge, error) {
	if app.browser {
		challenge, verifier, err := s.startBrowserWithScopes(ctx, tenantID, userID, origin, requested, mode)
		return ConsentChallenge{Browser: &challenge, Verifier: verifier}, err
	}
	challenge, err := s.startWithScopes(ctx, tenantID, userID, app, requested, mode)
	return ConsentChallenge{Device: &challenge}, err
}
