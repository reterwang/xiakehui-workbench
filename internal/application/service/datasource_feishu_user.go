package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/types"
)

const feishuWikiParentURL = types.FeishuWikiParentURLSetting

type feishuWikiUserTokens interface {
	AccessToken(
		ctx context.Context, tenantID uint64, userID string, app userauth.App, rejected string,
	) (string, time.Time, error)
	GrantRevision(ctx context.Context, tenantID uint64, userID string, app userauth.App) (string, error)
	AccessTokenForRevision(
		ctx context.Context, tenantID uint64, userID string, app userauth.App, rejected, revision string,
	) (string, time.Time, error)
}

func (s *DataSourceService) feishuWikiApp(credentials map[string]interface{}) (userauth.App, error) {
	if len(credentials) == 0 {
		if provider, ok := s.feishuWikiOAuth.(interface{ DefaultApp() (userauth.App, bool) }); ok {
			if app, configured := provider.DefaultApp(); configured {
				return app, nil
			}
			return userauth.App{}, datasource.ErrFeishuOAuthUnavailable
		}
		if provider, ok := s.feishuWikiOAuth.(interface{ PlatformApp() (userauth.App, bool) }); ok {
			if app, ok := provider.PlatformApp(); ok {
				return app, nil
			}
		}
	}
	return userauth.AppFromCredentials(credentials)
}

func feishuWikiWebUser(ctx context.Context, tenantID uint64) (string, error) {
	userID, _ := types.UserIDFromContext(ctx)
	requestTenantID, _ := types.TenantIDFromContext(ctx)
	if userID == "" || requestTenantID != tenantID || types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb {
		return "", errors.New("请使用当前侠客汇工作空间的用户账号授权飞书")
	}
	return userID, nil
}

func (s *DataSourceService) feishuUserContext(
	ctx context.Context, tenantID uint64, userID string, config *types.DataSourceConfig, revision *string,
) context.Context {
	return core.WithUserTokenProvider(ctx, func(ctx context.Context, rejected string) (string, time.Time, error) {
		if userID == "" || config == nil {
			return "", time.Time{}, datasource.ErrFeishuUserReauthorization
		}
		app, err := s.feishuWikiApp(config.Credentials)
		if err != nil {
			return "", time.Time{}, datasource.ErrFeishuUserReauthorization
		}
		if s.feishuWikiOAuth == nil {
			return "", time.Time{}, datasource.ErrFeishuOAuthUnavailable
		}
		if revision != nil {
			return s.feishuWikiOAuth.AccessTokenForRevision(ctx, tenantID, userID, app, rejected, *revision)
		}
		return s.feishuWikiOAuth.AccessToken(ctx, tenantID, userID, app, rejected)
	})
}

func (s *DataSourceService) dataSourceContext(
	ctx context.Context, ds *types.DataSource, config *types.DataSourceConfig,
) context.Context {
	if ds.Type == types.ConnectorTypeFeishu {
		revision := ds.FeishuGrantRevision
		return s.feishuUserContext(ctx, ds.TenantID, ds.FeishuUserID, config, &revision)
	}
	return ctx
}

func (s *DataSourceService) prepareFeishuUserSource(
	ctx context.Context, ds, existing *types.DataSource, cfg, oldCfg *types.DataSourceConfig,
) error {
	if existing != nil {
		ds.FeishuUserID = existing.FeishuUserID
	}
	if ds.Type != types.ConnectorTypeFeishu {
		return nil
	}
	userID, err := feishuWikiWebUser(ctx, ds.TenantID)
	if err != nil {
		return err
	}
	if ds.FeishuUserID != "" && ds.FeishuUserID != userID {
		return errors.New("请由绑定此数据源的配置者重新授权并验证同步范围")
	}
	if cfg == nil {
		return datasource.ErrInvalidConfig
	}
	parents, err := cfg.FeishuWikiParentURLs()
	if err != nil || len(parents) == 0 {
		return errors.New("请在数据源第二步授权并验证飞书父文档链接")
	}
	modes, err := cfg.FeishuWikiLinkModes(len(parents))
	if err != nil {
		return err
	}
	app, err := s.feishuWikiApp(cfg.Credentials)
	if err != nil {
		return err
	}
	if s.feishuWikiOAuth == nil {
		return datasource.ErrFeishuOAuthUnavailable
	}
	ds.FeishuGrantRevision, err = s.feishuWikiOAuth.GrantRevision(ctx, ds.TenantID, userID, app)
	if err != nil {
		return err
	}
	if len(cfg.Credentials) != 0 {
		cfg.Credentials = map[string]interface{}{"app_id": app.ID, "app_secret": app.Secret}
	}
	delete(cfg.Settings, "wiki_auth_mode")
	delete(cfg.Settings, "parse_mode")
	if existing != nil {
		ds.Status, ds.ErrorMessage = existing.Status, existing.ErrorMessage
		ds.LastSyncAt, ds.LastSyncCursor, ds.LastSyncResult = nil, nil, nil
		var oldParents []string
		var oldModes []string
		var oldAppID string
		if oldCfg != nil {
			oldParents, _ = oldCfg.FeishuWikiParentURLs()
			oldModes, _ = oldCfg.FeishuWikiLinkModes(len(oldParents))
			if oldApp, err := s.feishuWikiApp(oldCfg.Credentials); err == nil {
				oldAppID = oldApp.ID
			}
		}
		if existing.FeishuUserID == "" || existing.FeishuGrantRevision != ds.FeishuGrantRevision || !slices.Equal(parents, oldParents) ||
			!slices.Equal(modes, oldModes) || app.ID != oldAppID {
			cfg.Settings[feishuSettingResyncRequired] = true
		}
	}
	ds.FeishuUserID = userID
	ds.SyncDeletions = false
	ds.SyncMode = types.SyncModeIncremental
	ds.ConflictStrategy = types.ConflictStrategyOverwrite
	blob, err := cfg.ToJSON()
	if err != nil {
		return err
	}
	ds.Config = blob
	return nil
}

func feishuSyncAuthorizationError(ds *types.DataSource) error {
	if ds.Type != types.ConnectorTypeFeishu {
		return nil
	}
	if ds.FeishuRevalidationRequired {
		return datasource.ErrFeishuDataSourceRevalidation
	}
	if ds.FeishuUserID == "" || ds.ErrorMessage == datasource.ErrFeishuUserReauthorization.Error() {
		return datasource.ErrFeishuUserReauthorization
	}
	return nil
}

// applyFeishuBindingStatus projects an authorization pause without overwriting the
// source's saved status. A manually paused source stays paused after revalidation.
func (s *DataSourceService) applyFeishuBindingStatus(ctx context.Context, ds *types.DataSource) {
	if ds.Type != types.ConnectorTypeFeishu || ds.FeishuUserID == "" || s.feishuWikiOAuth == nil {
		return
	}
	cfg, err := ds.ParseConfig()
	if err != nil || cfg == nil {
		return
	}
	if errors.Is(s.checkFeishuBinding(ctx, ds, cfg), datasource.ErrFeishuDataSourceRevalidation) {
		ds.FeishuRevalidationRequired = true
		ds.Status = types.DataSourceStatusPaused
		ds.ErrorMessage = datasource.ErrFeishuDataSourceRevalidation.Error()
	}
}

func (s *DataSourceService) checkFeishuBinding(ctx context.Context, ds *types.DataSource, cfg *types.DataSourceConfig) error {
	app, err := s.feishuWikiApp(cfg.Credentials)
	if err != nil {
		return err
	}
	revision, err := s.feishuWikiOAuth.GrantRevision(ctx, ds.TenantID, ds.FeishuUserID, app)
	if errors.Is(err, datasource.ErrFeishuUserReauthorization) || (err == nil && revision != ds.FeishuGrantRevision) {
		return datasource.ErrFeishuDataSourceRevalidation
	}
	return err
}

func (s *DataSourceService) pauseFeishuAuthorization(ds *types.DataSource) {
	ds.Status = types.DataSourceStatusPaused
	ds.ErrorMessage = datasource.ErrFeishuUserReauthorization.Error()
	if s.scheduler != nil {
		s.scheduler.Remove(ds.ID)
	}
}
