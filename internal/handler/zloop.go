package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterZloopRoutes exposes the authenticated Zloop connection and import endpoints.
func RegisterZloopRoutes(router *gin.RouterGroup, db *gorm.DB, auth *AuthHandler, skills *SkillHandler) {
	client, err := zloop.Default()
	if err != nil {
		logger.Errorf(context.Background(), "Zloop configuration: %v", err)
	}
	routes := router.Group("/zloop")
	routes.GET("/me", zloopControl(client, db, auth, zloop.Status))
	routes.POST("/binding-attempts", zloopControl(client, db, auth, zloop.Start))
	routes.GET("/binding-attempts/:id", zloopControl(client, db, auth, zloop.Attempt))
	routes.POST("/check-connection", zloopControl(client, db, auth, zloop.Check))
	routes.DELETE("/binding", zloopControl(client, db, auth, zloop.Revoke))
	routes.GET("/business-domains", zloopBusinessDomains(client, db))
	registerZloopHistoryRoutes(routes, db, client)
	if skills != nil {
		if writer, ok := skills.catalog.(zloopSkillWriter); ok {
			registerZloopSkillRoutes(routes, db, client, writer)
		}
	}
}

func zloopBusinessDomains(client *zloop.Client, db *gorm.DB) gin.HandlerFunc {
	return func(request *gin.Context) {
		request.Header("Cache-Control", "no-store")
		ctx := request.Request.Context()
		actor, allowed := client.Actor(ctx, db)
		if !allowed {
			writeZloopImportError(request, &zloop.Failure{Code: "FORBIDDEN"})
			return
		}
		if request.Request.URL.RawQuery != "" || !emptyZloopBody(request.Request.Body) {
			writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ARGUMENTS"})
			return
		}
		domains, err := client.ListBusinessDomains(ctx, actor)
		if err != nil {
			writeZloopImportError(request, err)
			return
		}
		request.JSON(http.StatusOK, gin.H{"data": gin.H{"domains": domains}})
	}
}

func zloopControl(client *zloop.Client, db *gorm.DB, auth *AuthHandler, operation string) gin.HandlerFunc {
	return func(request *gin.Context) {
		request.Header("Cache-Control", "no-store")
		ctx := request.Request.Context()
		actor, allowed := client.Actor(ctx, db)
		if !allowed {
			if operation == zloop.Status {
				request.JSON(http.StatusOK, gin.H{"available": false})
				return
			}
			request.JSON(http.StatusForbidden, gin.H{"error": gin.H{"code": "FORBIDDEN"}})
			return
		}
		if request.Request.URL.RawQuery != "" || !emptyZloopBody(request.Request.Body) {
			request.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "INVALID_ARGUMENTS"}})
			return
		}
		if operation == zloop.Start && client.UsesVerifiedMembers() {
			uid, code := zloopBindingUID(request, db, auth, actor)
			if code != "" {
				status := http.StatusConflict
				payload := gin.H{"error": gin.H{"code": code}}
				switch code {
				case "COMPANY_VERIFICATION_REQUIRED":
					payload["verification_url"] = companySSOLoginURL(auth.configInfo.CompanySSO.PublicOrigin, zloop.ConnectionPath)
				case "IDENTITY_UNAVAILABLE":
					status = http.StatusServiceUnavailable
				case "FORBIDDEN":
					status = http.StatusForbidden
				}
				request.JSON(status, payload)
				return
			}
			actor.ExpectedUID = uid
		}
		reply, err := client.Control(ctx, actor, operation, request.Param("id"))
		if err != nil {
			var failure *zloop.Failure
			if errors.As(err, &failure) && failure.Code == "INVALID_ATTEMPT" {
				request.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": failure.Code}})
				return
			}
			if operation == zloop.Status {
				request.JSON(http.StatusOK, gin.H{"available": true, "error": gin.H{"code": "ADAPTER_UNAVAILABLE"}})
				return
			}
			request.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"code": "ADAPTER_UNAVAILABLE"}})
			return
		}
		if operation == zloop.Status {
			var status struct {
				Data  json.RawMessage `json:"data"`
				Error json.RawMessage `json:"error"`
			}
			if json.Unmarshal(reply.Body, &status) != nil {
				request.JSON(http.StatusOK, gin.H{"available": true, "error": gin.H{"code": "INVALID_ADAPTER_RESPONSE"}})
				return
			}
			request.JSON(http.StatusOK, gin.H{"available": true, "data": status.Data, "error": status.Error})
			return
		}
		status := reply.Status
		if status == http.StatusUnauthorized {
			status = http.StatusBadGateway
		}
		request.Data(status, "application/json", reply.Body)
	}
}

func zloopBindingUID(request *gin.Context, db *gorm.DB, auth *AuthHandler, actor zloop.Actor) (string, string) {
	ctx := request.Request.Context()
	identity := types.CompanyIdentity{Subject: actor.CompanySubject, WxID: actor.ExpectedUID}
	if identity.WxID == "" {
		if auth == nil || !auth.configInfo.CompanySSOEnabled() {
			return "", "IDENTITY_MAPPING_REQUIRED"
		}
		if request.GetHeader("Origin") != auth.configInfo.CompanySSO.PublicOrigin || request.GetHeader("X-WeKnora-SSO") != "1" {
			return "", "FORBIDDEN"
		}
		verifier, ok := auth.userService.(interface {
			VerifyCompanySSOIdentity(context.Context, string, []*http.Cookie) (types.CompanyIdentity, bool, error)
		})
		if !ok {
			return "", "IDENTITY_UNAVAILABLE"
		}
		verified, matchesAccount, err := verifier.VerifyCompanySSOIdentity(ctx, actor.UserID, request.Request.Cookies())
		if err != nil {
			return "", "COMPANY_VERIFICATION_REQUIRED"
		}
		identity = verified
		if (actor.CompanySubject == "" && !matchesAccount) ||
			(actor.CompanySubject != "" && actor.CompanySubject != identity.Subject) ||
			(identity.UserID != "" && identity.UserID != actor.UserID) {
			return "", "IDENTITY_MISMATCH"
		}
	}
	if !zloop.ValidCompanyUID(identity.WxID) {
		return "", "IDENTITY_MAPPING_REQUIRED"
	}
	var existing []types.CompanyIdentity
	result := db.WithContext(ctx).Select("user_id").Where("provider = ? AND user_id <> ? AND (subject = ? OR wx_id = ?)",
		"uniqueauth", actor.UserID, identity.Subject, identity.WxID).Limit(1).Find(&existing)
	if result.Error != nil {
		return "", "IDENTITY_UNAVAILABLE"
	}
	if result.RowsAffected != 0 {
		return "", "IDENTITY_ALREADY_BOUND"
	}
	return identity.WxID, ""
}

func emptyZloopBody(body io.Reader) bool {
	if body == nil {
		return true
	}
	content, err := io.ReadAll(io.LimitReader(body, 257))
	if err != nil || len(content) > 256 {
		return false
	}
	content = bytes.TrimSpace(content)
	return len(content) == 0 || bytes.Equal(content, []byte("{}"))
}
