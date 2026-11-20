package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type zloopCompanyStub struct {
	companyStubService
	identity types.CompanyIdentity
	matches  bool
	err      error
	calls    int
}

func (stub *zloopCompanyStub) VerifyCompanySSOIdentity(context.Context, string, []*http.Cookie) (types.CompanyIdentity, bool, error) {
	stub.calls++
	return stub.identity, stub.matches, stub.err
}

func TestZloopBindingUIDUsesVerifiedIdentity(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "company.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CompanyIdentity{}))
	require.NoError(t, db.Create(&types.CompanyIdentity{Provider: "uniqueauth", Subject: "alice-record", WxID: "qy-alice", UserID: "alice"}).Error)
	stub := &zloopCompanyStub{identity: types.CompanyIdentity{Subject: "bob-record", WxID: "qy-bob"}}
	origin := "https://kb.example.test"
	auth := NewAuthHandler(&config.Config{CompanySSO: &config.CompanySSOConfig{Enable: true, PublicOrigin: origin}}, stub, nil, nil, nil)
	request, _ := gin.CreateTestContext(httptest.NewRecorder())
	request.Request = httptest.NewRequest(http.MethodPost, origin+"/api/v1/zloop/binding-attempts", nil)
	alice := zloop.Actor{UserID: "alice", CompanySubject: "alice-record", ExpectedUID: "qy-alice"}
	bob := zloop.Actor{UserID: "bob"}
	uid, code := zloopBindingUID(request, db, auth, alice)
	require.Empty(t, code)
	require.Equal(t, "qy-alice", uid)
	_, code = zloopBindingUID(request, db, auth, bob)
	require.Equal(t, "FORBIDDEN", code)
	require.Zero(t, stub.calls)
	request.Request.Header.Set("Origin", origin)
	request.Request.Header.Set("X-WeKnora-SSO", "1")
	_, code = zloopBindingUID(request, db, auth, bob)
	require.Equal(t, "IDENTITY_MISMATCH", code)
	stub.matches = true
	uid, code = zloopBindingUID(request, db, auth, bob)
	require.Empty(t, code)
	require.Equal(t, "qy-bob", uid)
	stub.identity.WxID = "qy-alice"
	_, code = zloopBindingUID(request, db, auth, bob)
	require.Equal(t, "IDENTITY_ALREADY_BOUND", code)
	stub.err = errors.New("no verified company session")
	_, code = zloopBindingUID(request, db, auth, bob)
	require.Equal(t, "COMPANY_VERIFICATION_REQUIRED", code)
	var identities int64
	require.NoError(t, db.Model(&types.CompanyIdentity{}).Count(&identities).Error)
	require.EqualValues(t, 1, identities)
}
