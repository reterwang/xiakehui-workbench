package feishucli

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
)

// PermissionAction is the recovery action derived from a structured CLI permission error.
type PermissionAction struct {
	Kind      string `json:"kind"`
	Scope     string `json:"scope,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

const (
	missingScope           = "missing_scope"
	tokenScopeInsufficient = "token_scope_insufficient"
	appScopeMissing        = "app_scope_not_applied"
	resourceDenied         = "permission_denied"
)

func documentCommand(command []string) bool {
	if len(command) < 2 {
		return false
	}
	domain := command[0]
	switch domain {
	case "api":
		if len(command) < 3 {
			return false
		}
		path, ok := strings.CutPrefix(command[2], "/open-apis/")
		if !ok {
			return false
		}
		domain, _, _ = strings.Cut(path, "/")
	case "search":
		return command[1] == "+docs"
	}
	return domain == "whiteboard" || userauth.IsDocumentScope(domain+":operation")
}

func documentPermissionError(request Request, result Result) (string, []string) {
	if result.ExitCode <= 0 || result.ExitCode == 10 || result.Error != "" || result.TimedOut || result.Truncated ||
		!documentCommand(request.Command) {
		return "", nil
	}
	var envelope struct {
		OK       *bool  `json:"ok"`
		Identity string `json:"identity"`
		Error    struct {
			Type    string   `json:"type"`
			Subtype string   `json:"subtype"`
			Scopes  []string `json:"missing_scopes"`
		} `json:"error"`
	}
	stderr := strings.TrimSpace(result.Stderr)
	for strings.HasPrefix(stderr, "[lark-cli] [WARN] proxy ") {
		_, stderr, _ = strings.Cut(stderr, "\n")
		stderr = strings.TrimSpace(stderr)
	}
	if json.Unmarshal([]byte(stderr), &envelope) != nil || envelope.OK == nil || *envelope.OK ||
		envelope.Identity != "user" || envelope.Error.Type != "authorization" {
		return "", nil
	}
	var candidates []string
	for _, scope := range envelope.Error.Scopes {
		if userauth.IsDocumentScope(scope) && !slices.Contains(candidates, scope) {
			candidates = append(candidates, scope)
		}
	}
	switch envelope.Error.Subtype {
	case missingScope, tokenScopeInsufficient:
		if len(candidates) == 0 {
			return "", nil
		}
		return missingScope, candidates
	case appScopeMissing:
		if len(envelope.Error.Scopes) != 0 && len(candidates) == 0 {
			return "", nil
		}
	case resourceDenied:
		return resourceDenied, nil
	default:
		return "", nil
	}
	return envelope.Error.Subtype, candidates
}

func specificScope(candidates []string, readOnly bool) string {
	var best string
	for _, candidate := range candidates {
		if best == "" || scopeSpecificity(candidate, readOnly) > scopeSpecificity(best, readOnly) {
			best = candidate
		}
	}
	return best
}

func scopeSpecificity(scope string, readOnly bool) int {
	specificity := strings.Count(scope, ":") + strings.Count(scope, ".")
	operation := scope[strings.LastIndex(scope, ":")+1:]
	if readOnly && slices.Contains([]string{"readonly", "read", "read_one", "retrieve", "download"}, operation) {
		specificity += 100
	}
	return specificity
}

func selectDocumentPermission(
	alternatives, available, granted []string, readOnly bool,
) *PermissionAction {
	var enabled []string
	for _, scope := range alternatives {
		if slices.Contains(available, scope) {
			if slices.Contains(granted, scope) {
				return nil
			}
			enabled = append(enabled, scope)
		}
	}
	if scope := specificScope(enabled, readOnly); scope != "" {
		return &PermissionAction{Kind: "user_scope", Scope: scope}
	}
	return &PermissionAction{Kind: "app_scope", Scope: specificScope(alternatives, readOnly)}
}

func (s *Service) documentPermissionAction(
	ctx context.Context, actor Actor, app userauth.App, request Request, result Result,
) *PermissionAction {
	kind, alternatives := documentPermissionError(request, result)
	readOnly := request.Risk == "read" || (len(request.Command) > 1 &&
		request.Command[0] == "api" && request.Command[1] == "GET")
	switch kind {
	case resourceDenied:
		return &PermissionAction{Kind: "resource_access"}
	case appScopeMissing:
		return &PermissionAction{Kind: "app_scope", Scope: specificScope(alternatives, readOnly)}
	case missingScope:
	default:
		return nil
	}
	available, err := s.OAuth.AvailableUserScopes(ctx, app)
	if err != nil {
		return nil
	}
	status, err := s.OAuth.Status(ctx, actor.TenantID, actor.UserID, app)
	if err != nil {
		return nil
	}
	action := selectDocumentPermission(alternatives, available, status.Scopes, readOnly)
	if action == nil || action.Kind != "user_scope" {
		return action
	}
	req, err := s.OAuth.NewDocumentRequest(ctx, actor.TenantID, actor.UserID, app, action.Scope)
	if err != nil {
		return nil
	}
	action.RequestID = req.ID
	return action
}
