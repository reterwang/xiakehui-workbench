package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestCompanySSORegistrationUsesBaselinePolicy(t *testing.T) {
	for _, mode := range []string{config.AuthRegistrationModeSelfServe, config.AuthRegistrationModeInviteOnly} {
		called := false
		us := &stubRegisterUserService{register: func(context.Context, *types.RegisterRequest) (*types.User, error) {
			called = true
			return &types.User{ID: "new", Username: "alice", Email: "alice@example.com"}, nil
		}}
		h := NewAuthHandler(&config.Config{
			Auth:       &config.AuthConfig{RegistrationMode: mode},
			CompanySSO: &config.CompanySSOConfig{Enable: true},
		}, us, nil, nil, nil)
		w := doRegister(t, newRegisterTestRouter(h), validRegisterBody())
		if mode == config.AuthRegistrationModeSelfServe {
			if w.Code != http.StatusCreated || !called {
				t.Fatalf("company registration rejected: %d %s", w.Code, w.Body.String())
			}
		} else if w.Code != http.StatusForbidden || called {
			t.Fatal("baseline registration gate bypassed")
		}
	}
}
