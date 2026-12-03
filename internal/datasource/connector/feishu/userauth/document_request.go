package userauth

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"
)

const (
	documentRequestTTL           = 10 * time.Minute
	maxDocumentRequestsPerMember = 8
)

var errDocumentRequestExpired = errors.New("补授权链接不可用或已过期，请回到对话重新申请")

// DocumentConsentRequest is the public preview of a one-time scope request.
type DocumentConsentRequest struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	ExpiresAt time.Time `json:"expires_at"`
}

type documentConsentEntry struct {
	DocumentConsentRequest
	owner          attemptOwner
	appFingerprint string
}

// DocumentConsentChallenge carries the device or browser consent flow selected by the app.
type DocumentConsentChallenge struct {
	Device   *DeviceChallenge
	Browser  *BrowserChallenge
	Verifier string
}

// NewDocumentRequest issues a short-lived link without initiating OAuth.
func (s *Service) NewDocumentRequest(
	ctx context.Context, tenantID uint64, userID string, app App, scope string,
) (DocumentConsentRequest, error) {
	configuredApp, ok := s.DefaultApp()
	if !ok || configuredApp != app || !IsDocumentScope(scope) {
		return DocumentConsentRequest{}, errDocumentRequestExpired
	}
	if err := s.checkDocumentExpansion(ctx, tenantID, userID, app, scope); err != nil {
		return DocumentConsentRequest{}, err
	}
	owner := attemptOwner{tenantID, userID}
	fingerprint := app.fingerprint()
	now := time.Now().UTC()
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	var existing DocumentConsentRequest
	memberRequests := 0
	for id, request := range s.documentRequests {
		if !now.Before(request.ExpiresAt) {
			delete(s.documentRequests, id)
			continue
		}
		if request.owner == owner {
			memberRequests++
			if request.Scope == scope && request.appFingerprint == fingerprint {
				existing = request.DocumentConsentRequest
			}
		}
	}
	if existing.ID != "" {
		return existing, nil
	}
	if memberRequests >= maxDocumentRequestsPerMember || len(s.documentRequests) >= maxPending {
		return DocumentConsentRequest{}, errors.New("飞书授权请求过多，请稍后再试")
	}
	request := DocumentConsentRequest{ID: rand.Text(), Scope: scope, ExpiresAt: now.Add(documentRequestTTL)}
	s.documentRequests[request.ID] = documentConsentEntry{request, owner, fingerprint}
	return request, nil
}

// DocumentRequest previews a link belonging to the caller.
func (s *Service) DocumentRequest(tenantID uint64, userID, id string) (DocumentConsentRequest, error) {
	app, ok := s.DefaultApp()
	if !ok || id == "" {
		return DocumentConsentRequest{}, errDocumentRequestExpired
	}
	req, err := s.documentRequest(attemptOwner{tenantID, userID}, id, app, false)
	if err != nil {
		return DocumentConsentRequest{}, err
	}
	return req, nil
}

// StartDocumentRequest consumes the link and initiates consent for the requested scope.
func (s *Service) StartDocumentRequest(
	ctx context.Context, tenantID uint64, userID, id, origin string,
) (DocumentConsentChallenge, error) {
	app, ok := s.DefaultApp()
	if !ok {
		return DocumentConsentChallenge{}, errDocumentRequestExpired
	}
	owner := attemptOwner{tenantID, userID}
	request, err := s.documentRequest(owner, id, app, false)
	if err != nil {
		return DocumentConsentChallenge{}, err
	}
	if err := s.checkDocumentExpansion(ctx, tenantID, userID, app, request.Scope); err != nil {
		return DocumentConsentChallenge{}, err
	}
	available, err := s.AvailableUserScopes(ctx, app)
	if err != nil {
		return DocumentConsentChallenge{}, err
	}
	if !slices.Contains(available, request.Scope) {
		return DocumentConsentChallenge{}, errors.New("飞书应用未开通这项权限，请联系应用管理员")
	}
	if _, err := s.documentRequest(owner, id, app, true); err != nil {
		return DocumentConsentChallenge{}, err
	}
	requested := []string{"offline_access", request.Scope}
	if app.browser {
		challenge, verifier, err := s.startBrowserWithScopes(
			ctx, tenantID, userID, origin, requested, consentDocumentExpansion,
		)
		return DocumentConsentChallenge{Browser: &challenge, Verifier: verifier}, err
	}
	challenge, err := s.startWithScopes(ctx, tenantID, userID, app, requested, consentDocumentExpansion)
	return DocumentConsentChallenge{Device: &challenge}, err
}

func (s *Service) documentRequest(
	owner attemptOwner, id string, app App, consume bool,
) (DocumentConsentRequest, error) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	entry, ok := s.documentRequests[id]
	if !ok || entry.owner != owner || entry.appFingerprint != app.fingerprint() || !time.Now().Before(entry.ExpiresAt) {
		return DocumentConsentRequest{}, errDocumentRequestExpired
	}
	if consume {
		delete(s.documentRequests, id)
	}
	return entry.DocumentConsentRequest, nil
}

func (s *Service) checkDocumentExpansion(
	ctx context.Context, tenantID uint64, userID string, app App, scope string,
) error {
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return err
	}
	row, err := s.load(s.db.WithContext(ctx), tenantID, userID, app)
	if err != nil || !time.Now().Before(row.RefreshExpiresAt) || len(strings.Fields(row.GrantedScopes)) == 0 {
		return errors.New("原飞书授权已失效或未核验，请在连接页更新授权")
	}
	if slices.Contains(strings.Fields(row.GrantedScopes), scope) {
		return errors.New("这项飞书权限已授权，请刷新连接后核对")
	}
	return nil
}
