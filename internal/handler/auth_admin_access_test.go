package handler

import (
	"bytes"
	"context"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminInvitationRequiresSystemAdmin(t *testing.T) {
	h := &AuthHandler{}
	for _, fn := range []gin.HandlerFunc{h.AdminInvitation, h.RotateAdminInvitation} {
		r := gin.New()
		r.GET("/", fn)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("anonymous invitation exposed: %d", w.Code)
		}
	}
}

func TestAdminRegisterValidatesInvitationBeforeProvisioning(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE admin_invitations (id INTEGER PRIMARY KEY,code TEXT,updated_by TEXT,updated_at DATETIME)").Error; err != nil {
		t.Fatal(err)
	}
	calls := 0
	users := &stubRegisterUserService{register: func(_ context.Context, r *types.RegisterRequest) (*types.User, error) {
		calls++
		return &types.User{ID: "admin-new", IsSystemAdmin: r.SystemAdmin}, nil
	}}
	access := service.NewAdminAccessService(db, users)
	code, err := access.Invitation(context.Background(), "admin", false)
	if err != nil {
		t.Fatal(err)
	}
	h := NewAuthHandler(&config.Config{Auth: &config.AuthConfig{}}, users, nil, nil, nil)
	h.SetAdminAccess(access)
	router := gin.New()
	router.POST("/", h.AdminRegister)
	for _, row := range []struct {
		code   string
		status int
	}{{"", 400}, {"wrong", 403}, {code, 201}} {
		body := `{"username":"alice","email":"alice@example.com","password":"Password123","invitation_code":"` + row.code + `","is_system_admin":true}`
		req := httptest.NewRequest("POST", "/", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != row.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		if row.status == 201 && !bytes.Contains(w.Body.Bytes(), []byte(`"is_system_admin":true`)) {
			t.Fatal("administrator role not returned")
		}
	}
	if calls != 1 {
		t.Fatal("invalid invitation provisioned user")
	}
}

type invitationActorStub struct {
	interfaces.UserService
	user *types.User
}

func (s *invitationActorStub) GetUserByID(context.Context, string) (*types.User, error) {
	return s.user, nil
}
func TestAdminInvitationRejectsOrdinaryAndStaleAdmin(t *testing.T) {
	for _, actor := range []struct {
		flag bool
		user *types.User
	}{
		{false, &types.User{IsActive: true}},
		{true, &types.User{IsActive: true}},
		{true, &types.User{IsActive: false, IsSystemAdmin: true}},
	} {
		h := &AuthHandler{userService: &invitationActorStub{user: actor.user}}
		r := gin.New()
		r.GET("/", h.AdminInvitation)
		req := httptest.NewRequest("GET", "/", nil)
		ctx := context.WithValue(req.Context(), types.UserIDContextKey, "actor")
		ctx = context.WithValue(ctx, types.SystemAdminContextKey, actor.flag)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req.WithContext(ctx))
		if w.Code != 403 {
			t.Fatalf("unqualified actor accepted %d", w.Code)
		}
	}
}
