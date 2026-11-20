package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterZloopRoutes(router *gin.RouterGroup, db *gorm.DB) {
	client, err := zloop.Default()
	if err != nil {
		logger.Errorf(context.Background(), "Zloop pilot configuration: %v", err)
	}
	routes := router.Group("/zloop")
	routes.GET("/me", zloopControl(client, db, zloop.Status))
	routes.POST("/binding-attempts", zloopControl(client, db, zloop.Start))
	routes.GET("/binding-attempts/:id", zloopControl(client, db, zloop.Attempt))
	routes.POST("/check-connection", zloopControl(client, db, zloop.Check))
	routes.DELETE("/binding", zloopControl(client, db, zloop.Revoke))
}

func zloopControl(client *zloop.Client, db *gorm.DB, operation string) gin.HandlerFunc {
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
