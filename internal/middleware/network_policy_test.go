package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func TestUnrestrictedNetworkPreservesEmbedAuthentication(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	gin.SetMode(gin.TestMode)
	svc := &fakeEmbedChannelService{channels: map[string]*types.EmbedChannel{
		"internal": {ID: "internal", TenantID: 11, Enabled: true, PublishToken: "em_test"},
	}}
	r := gin.New()
	r.GET("/embed/:channel_id", EmbedAuth(svc, &fakeTenantService{tenant: &types.Tenant{ID: 11}}, nil),
		func(c *gin.Context) { c.Status(http.StatusOK) })
	for _, tc := range []struct {
		token string
		want  int
	}{{"", http.StatusUnauthorized}, {"em_wrong", http.StatusUnauthorized}, {"em_test", http.StatusOK}} {
		req := httptest.NewRequest(http.MethodGet, "/embed/internal", nil)
		req.Header.Set("Origin", "http://192.168.95.47:3453")
		if tc.token != "" {
			req.Header.Set("Authorization", "Embed "+tc.token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("token case %q: status=%d body=%s", tc.token, w.Code, w.Body.String())
		}
	}
	svc.channels["internal"].Enabled = false
	req := httptest.NewRequest(http.MethodGet, "/embed/internal", nil)
	req.Header.Set("Authorization", "Embed em_test")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("disabled channel status=%d", w.Code)
	}
}
