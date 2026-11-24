package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSessionManagementRequiresVerifiedWebUser(t *testing.T) {
	tenant := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	webUser := types.Principal{Type: types.PrincipalWebUser, ID: "web-owner"}
	for _, ctx := range []context.Context{
		context.WithValue(tenant, types.UserIDContextKey, webUser.ID),
		types.WithPrincipal(tenant, webUser),
		types.WithPrincipalAuthSource(types.WithPrincipal(tenant, webUser), types.AuthSourceAPIPlatformKey),
		types.WithPrincipalAuthSource(types.WithPrincipal(tenant, types.Principal{Type: types.PrincipalIMUser, ID: "im-user"}), types.AuthSourceWeb),
	} {
		_, _, err := sessionManagementScope(ctx)
		appError, ok := apperrors.IsAppError(err)
		require.True(t, ok)
		require.Equal(t, http.StatusForbidden, appError.HTTPCode)
	}
	ctx := types.WithPrincipalAuthSource(types.WithPrincipal(tenant, webUser), types.AuthSourceWeb)
	tenantID, ownerID, err := sessionManagementScope(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 7, tenantID)
	require.Equal(t, webUser.ID, ownerID)
}

func TestSessionMatchExcerptCentersOnMatchAndBoundsUnicode(t *testing.T) {
	content := strings.Repeat("前", 150) + "\n采购 Case\t" + strings.Repeat("后", 150)
	excerpt := sessionMatchExcerpt(content, "采购 case")
	require.Contains(t, excerpt, "采购 Case")
	require.NotContains(t, excerpt, "\n")
	require.NotContains(t, excerpt, "\t")
	require.True(t, strings.HasPrefix(excerpt, "…"))
	require.True(t, strings.HasSuffix(excerpt, "…"))
	require.LessOrEqual(t, utf8.RuneCountInString(excerpt), 122)
}
