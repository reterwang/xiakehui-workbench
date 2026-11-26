package core

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
)

// UserTokenProvider returns a user access token and can replace one the API rejected.
type UserTokenProvider func(ctx context.Context, rejected string) (string, time.Time, error)

type (
	userTokenContextKey struct{}
	userTokenRetried    struct{}
)

// WithUserTokenProvider binds a user grant to one connector operation.
func WithUserTokenProvider(ctx context.Context, provider UserTokenProvider) context.Context {
	return context.WithValue(ctx, userTokenContextKey{}, provider)
}

// UserTokenProviderFromContext returns nil if the operation has no user grant.
func UserTokenProviderFromContext(ctx context.Context) UserTokenProvider {
	provider, _ := ctx.Value(userTokenContextKey{}).(UserTokenProvider)
	return provider
}

// NewUserClient uses a user grant for Feishu requests and does not follow redirects.
func NewUserClient(provider UserTokenProvider) *Client {
	client := NewClient(&Config{BaseURL: feishuOpenBaseURL})
	client.userToken = provider
	client.httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

// UsesUserToken reports whether the client acts on behalf of a Feishu user.
func (c *Client) UsesUserToken() bool { return c.userToken != nil }

func (c *Client) getAccessToken(ctx context.Context) (string, error) {
	if !c.UsesUserToken() {
		return c.GetTenantAccessToken(ctx)
	}
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.tokenCache != "" && time.Until(c.tokenExpAt) > 30*time.Second {
		return c.tokenCache, nil
	}
	return c.loadUserToken(ctx, "")
}

func (c *Client) loadUserToken(ctx context.Context, rejected string) (string, error) {
	token, expiresAt, err := c.userToken(ctx, rejected)
	if err != nil {
		return "", err
	}
	if token == "" || !time.Now().Before(expiresAt) {
		return "", datasource.ErrFeishuUserReauthorization
	}
	c.tokenCache, c.tokenExpAt = token, expiresAt
	return token, nil
}

func (c *Client) refreshRejectedUserToken(ctx context.Context, rejected string) error {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.tokenCache != rejected && c.tokenCache != "" && time.Now().Before(c.tokenExpAt) {
		return nil
	}
	_, err := c.loadUserToken(ctx, rejected)
	return err
}

func rejectedUserToken(status int, body []byte) bool {
	var result ApiResponse
	if json.Unmarshal(body, &result) == nil {
		switch result.Code {
		case 99991663, 99991677:
			return true
		case 99991668:
			return status == http.StatusUnauthorized ||
				result.Msg == "Invalid access token for authorization. Please make a request with token attached."
		}
		if result.Code != 0 {
			return false
		}
	}
	return status == http.StatusUnauthorized
}
