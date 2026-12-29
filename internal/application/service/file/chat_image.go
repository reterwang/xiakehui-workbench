package file

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

func SaveChatImage(ctx context.Context, svc interfaces.FileService, tenantID uint64, data []byte, mediaType string) (string, error) {
	if svc == nil {
		return "", fmt.Errorf("chat image storage is unavailable")
	}
	extension := ".png"
	switch mediaType {
	case "image/jpeg":
		extension = ".jpg"
	case "image/gif":
		extension = ".gif"
	case "image/webp":
		extension = ".webp"
	}
	return svc.SaveBytes(ctx, data, tenantID, "chat-images/"+uuid.NewString()+extension, false)
}

func ResolveChatImageStorage(ctx context.Context, storageProvider string,
	defaultService interfaces.FileService, resolver interfaces.StorageBackendResolver,
) interfaces.FileService {
	tenant, _ := ctx.Value(types.TenantInfoContextKey).(*types.Tenant)
	if tenant == nil {
		return defaultService
	}
	if resolver != nil {
		svc, resolvedProvider, err := resolver.ResolveFileService(ctx, tenant, "", storageProvider, "")
		if err == nil && svc != nil {
			logger.Infof(ctx, "[image-storage] using storage instance provider=%s for image uploads", resolvedProvider)
			return svc
		}
		if err != nil {
			logger.Warnf(ctx, "[image-storage] failed to resolve storage instance for provider=%s: %v", storageProvider, err)
		}
	}
	if strings.TrimSpace(storageProvider) == "" || tenant.StorageEngineConfig == nil {
		return defaultService
	}

	svc, resolvedProvider, err := NewFileServiceFromStorageConfig(storageProvider, tenant.StorageEngineConfig, "")
	if err != nil {
		logger.Warnf(ctx, "[image-storage] failed to create %s file service: %v, fallback to default", storageProvider, err)
		return defaultService
	}
	logger.Infof(ctx, "[image-storage] using provider=%s for image uploads", resolvedProvider)
	return svc
}
