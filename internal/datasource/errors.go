package datasource

import (
	"errors"
	"fmt"
	"strings"
)

// Error definitions for datasource operations
var (
	// Connector errors
	ErrConnectorNil       = errors.New("connector is nil")
	ErrConnectorTypeEmpty = errors.New("connector type is empty")
	ErrConnectorNotFound  = errors.New("connector type not found in registry")

	// DataSource errors
	ErrDataSourceNotFound  = errors.New("data source not found")
	ErrDataSourceInvalid   = errors.New("data source configuration is invalid")
	ErrDataSourceNotActive = errors.New("data source is not active")

	// Configuration errors
	ErrInvalidConfig                      = errors.New("invalid configuration")
	ErrInvalidCredentials                 = errors.New("invalid credentials")
	ErrFeishuUserReauthorization          = errors.New("飞书账号授权已失效，请在数据源第二步重新授权")
	ErrFeishuDataSourceRevalidation error = feishuDataSourceRevalidationError{}
	ErrFeishuOAuthUnavailable             = errors.New("飞书账号授权未配置，请联系平台管理员")

	// Sync errors
	ErrSyncFailed       = errors.New("sync operation failed")
	ErrSyncCanceled     = errors.New("sync operation was canceled")
	ErrFetchFailed      = errors.New("failed to fetch items from source")
	ErrResourceNotFound = errors.New("resource not found in source system")

	// Knowledge base errors
	ErrKnowledgeBaseNotFound = errors.New("knowledge base not found")

	// Sync log errors
	ErrSyncLogNotFound = errors.New("sync log not found")
)

type feishuDataSourceRevalidationError struct{}

func (feishuDataSourceRevalidationError) Error() string {
	return "飞书连接已断开或更换账号，请在数据源中测试连接并保存后继续同步"
}

func (feishuDataSourceRevalidationError) Unwrap() error { return ErrFeishuUserReauthorization }

// PartialFetchError indicates that some resources were fetched successfully but
// others failed. The caller should process Items (if any), persist an updated
// cursor when provided, and surface Details to the user as a partial sync.
type PartialFetchError struct {
	Details []string
}

func (e *PartialFetchError) Error() string {
	if e == nil || len(e.Details) == 0 {
		return "partial fetch: some resources failed"
	}
	return fmt.Sprintf("partial fetch: %s", strings.Join(e.Details, "; "))
}

// FeishuWikiScopeError describes an invalid or inaccessible Wiki sync scope.
type FeishuWikiScopeError struct {
	Message string
}

func (e *FeishuWikiScopeError) Error() string { return e.Message }
