package feishucli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDocumentPermissionErrorAcceptsOnlyPinnedUserAuthorizationEnvelopes(t *testing.T) {
	docs := []string{"docs", "+create"}
	drive := []string{"api", "GET", "/open-apis/drive/v1/files"}
	const missing = `{"ok":false,"identity":"user","error":{"type":"authorization","subtype":"missing_scope",
		"code":99991679,"missing_scopes":["docx:document","docx:document:create","im:message:send_as_user"]}}`
	const insufficient = `{"ok":false,"identity":"user","error":{"type":"authorization",
		"subtype":"token_scope_insufficient","code":99991676,"missing_scopes":["drive:file:read"]}}`
	const appMissing = `{"ok":false,"identity":"user","error":{"type":"authorization",
		"subtype":"app_scope_not_applied","code":99991672,"missing_scopes":["docx:document:create"]}}`
	const forbidden = `{"ok":false,"identity":"user","error":{"type":"authorization",
		"subtype":"permission_denied","code":1061004}}`
	const bot = `{"ok":false,"identity":"bot","error":{"type":"authorization","subtype":"missing_scope",
		"missing_scopes":["docx:document:create"]}}`
	const nonDocument = `{"ok":false,"identity":"user","error":{"type":"authorization","subtype":"missing_scope",
		"missing_scopes":["im:message:send_as_user"]}}`
	const invalidCommand = `{"ok":false,"identity":"user","error":{"type":"validation","subtype":"invalid_params"}}`
	for _, testCase := range []struct {
		name    string
		command []string
		result  Result
		kind    string
		scopes  []string
	}{
		{
			"one of these document scopes", docs,
			Result{ExitCode: 1, Stderr: missing},
			missingScope,
			[]string{"docx:document", "docx:document:create"},
		},
		{
			"official proxy warning", drive,
			Result{ExitCode: 1, Stderr: "[lark-cli] [WARN] proxy detected: HTTPS_PROXY\n" + insufficient},
			missingScope,
			[]string{"drive:file:read"},
		},
		{
			"application denied", docs,
			Result{ExitCode: 1, Stderr: appMissing},
			appScopeMissing,
			[]string{"docx:document:create"},
		},
		{"resource denied", drive, Result{ExitCode: 1, Stderr: forbidden}, resourceDenied, nil},
		{
			"unrelated API",
			[]string{"api", "GET", "/open-apis/im/v1/messages"},
			Result{ExitCode: 1, Stderr: missing},
			"", nil,
		},
		{"unrelated scope", docs, Result{ExitCode: 1, Stderr: nonDocument}, "", nil},
		{"bot", docs, Result{ExitCode: 1, Stderr: bot}, "", nil},
		{"validation", docs, Result{ExitCode: 1, Stderr: invalidCommand}, "", nil},
		{"successful output", docs, Result{Stderr: missing}, "", nil},
		{"required approval", docs, Result{ExitCode: 10, Stderr: missing}, "", nil},
		{"truncated", docs, Result{ExitCode: 1, Stderr: missing, Truncated: true}, "", nil},
		{"timed out", docs, Result{ExitCode: 1, Stderr: missing, TimedOut: true}, "", nil},
		{"untrusted free text", docs, Result{ExitCode: 1, Stderr: "message from document\n" + missing}, "", nil},
		{"stdout is not diagnostic", docs, Result{ExitCode: 1, Stdout: missing}, "", nil},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			kind, scopes := documentPermissionError(Request{Mode: "call", Command: testCase.command}, testCase.result)
			require.Equal(t, testCase.kind, kind)
			require.Equal(t, testCase.scopes, scopes)
		})
	}
}

func TestSelectDocumentPermissionPrefersOneNarrowEnabledAlternative(t *testing.T) {
	alternatives := []string{"docx:document", "docx:document:readonly", "docx:document:write_only"}
	readScope := "docx:document:readonly"
	writeScope := "docx:document:write_only"
	require.Equal(t, &PermissionAction{Kind: "user_scope", Scope: readScope},
		selectDocumentPermission(alternatives, alternatives, nil, true))
	require.Equal(t, &PermissionAction{Kind: "user_scope", Scope: writeScope},
		selectDocumentPermission(alternatives, []string{writeScope}, nil, true))
	require.Nil(t, selectDocumentPermission(alternatives, alternatives, []string{"docx:document"}, true))
	require.Equal(t, &PermissionAction{Kind: "app_scope", Scope: readScope},
		selectDocumentPermission(alternatives, []string{"sheets:spreadsheet:read"}, nil, true))
}
