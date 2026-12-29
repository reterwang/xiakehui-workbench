package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	zloopSkillAvailable = "available"
	zloopSkillImported  = "imported"
	zloopSkillConflict  = "name_conflict"
)

type zloopSkillSource interface {
	ListSkills(context.Context, zloop.Actor, zloop.SkillFilter) (zloop.SkillList, error)
	ResolveSkill(context.Context, zloop.Actor, string) (zloop.SkillCandidate, error)
	ReadSkillArchive(context.Context, zloop.Actor, string) ([]byte, error)
}

type zloopSkillWriter interface {
	ImportZloopSkill(context.Context, zloop.SkillCandidate, []byte) (*types.TenantSkillCatalogEntity, bool, error)
}

type zloopSkillImport struct {
	db     *gorm.DB
	source zloopSkillSource
	writer zloopSkillWriter
}

func registerZloopSkillRoutes(routes *gin.RouterGroup, db *gorm.DB, client *zloop.Client, writer zloopSkillWriter) {
	skills := zloopSkillImport{db: db, source: client, writer: writer}
	register := func(path string, operation func(*gin.Context, zloop.Actor)) {
		routes.POST(path, func(request *gin.Context) {
			request.Header("Cache-Control", "no-store")
			ctx := request.Request.Context()
			actor, allowed := client.Actor(ctx, db)
			principal, _ := types.PrincipalFromContext(ctx)
			if !allowed || principal.ActingVia != "" || actor.UserID != types.CallerFromContext(ctx).UserID {
				writeZloopImportError(request, &zloop.Failure{Code: "FORBIDDEN"})
				return
			}
			operation(request, actor)
		})
	}
	register("/skills/candidates", skills.list)
	register("/skills/import", skills.importSkill)
}

func (skills zloopSkillImport) list(request *gin.Context, actor zloop.Actor) {
	var filter zloop.SkillFilter
	if !decodeZloopImportBody(request, &filter) || filter.Page < 1 || filter.Page > zloop.MaxSkillPage ||
		utf8.RuneCountInString(filter.Keyword) > 100 || strings.IndexFunc(filter.Keyword, unicode.IsControl) != -1 {
		writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ARGUMENTS"})
		return
	}
	filter.Keyword = strings.TrimSpace(filter.Keyword)
	ctx := request.Request.Context()
	page, err := skills.source.ListSkills(ctx, actor, filter)
	if err != nil {
		writeZloopImportError(request, err)
		return
	}
	for _, item := range page.Items {
		if !item.Valid() || !zloop.ValidHistoryHandle(item.Handle) {
			writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"})
			return
		}
	}
	states, err := skills.localStates(ctx, actor, page.Items)
	if err != nil {
		writeZloopImportError(request, err)
		return
	}
	type candidate struct {
		Key         string `json:"key"`
		Handle      string `json:"handle,omitempty"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Version     int    `json:"version"`
		Status      string `json:"status"`
		Source      string `json:"source,omitempty"`
	}
	items := make([]candidate, 0, len(page.Items))
	for _, item := range page.Items {
		status := states.status(item)
		entry := candidate{
			Key: item.Origin, Name: item.Name, Description: item.Description, Version: item.Version, Status: status, Source: item.Source,
		}
		if status == zloopSkillAvailable {
			entry.Handle = item.Handle
		}
		items = append(items, entry)
	}
	request.JSON(http.StatusOK, gin.H{"data": gin.H{"items": items, "next_page": page.NextPage}})
}

func (skills zloopSkillImport) importSkill(request *gin.Context, actor zloop.Actor) {
	var selection struct {
		Handle string `json:"handle"`
	}
	if !decodeZloopImportBody(request, &selection) || !zloop.ValidHistoryHandle(selection.Handle) {
		writeZloopImportError(request, &zloop.Failure{Code: "INVALID_ARGUMENTS"})
		return
	}
	ctx, cancel := context.WithTimeout(request.Request.Context(), 70*time.Second)
	defer cancel()
	result, err := skills.importSelection(ctx, actor, selection.Handle)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = &zloop.Failure{Code: "UPSTREAM_TIMEOUT"}
		}
		writeZloopImportError(request, err)
		return
	}
	request.JSON(http.StatusOK, gin.H{"data": gin.H{"status": result}})
}

func (skills zloopSkillImport) importSelection(ctx context.Context, actor zloop.Actor, handle string) (string, error) {
	candidate, err := skills.source.ResolveSkill(ctx, actor, handle)
	if err != nil {
		return "", err
	}
	if !candidate.Valid() {
		return "", &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	states, err := skills.localStates(ctx, actor, []zloop.SkillCandidate{candidate})
	if err != nil {
		return "", err
	}
	switch states.status(candidate) {
	case zloopSkillImported:
		return "skipped", nil
	case zloopSkillConflict:
		return "", &zloop.Failure{Code: "SKILL_NAME_CONFLICT"}
	}
	var archive []byte
	if candidate.Remote() {
		if !candidate.ValidReference() {
			return "", &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"}
		}
	} else {
		archive, err = skills.source.ReadSkillArchive(ctx, actor, handle)
		if err != nil {
			return "", err
		}
	}
	_, created, err := skills.writer.ImportZloopSkill(ctx, candidate, archive)
	if errors.Is(err, service.ErrSkillBundleInvalid) {
		return "", &zloop.Failure{Code: "SKILL_BUNDLE_INVALID"}
	}
	if appError, ok := errors.AsType[*apperrors.AppError](err); ok && appError.HTTPCode == http.StatusConflict {
		return "", &zloop.Failure{Code: "SKILL_NAME_CONFLICT"}
	}
	if err != nil {
		return "", err
	}
	if !created {
		return "skipped", nil
	}
	return "success", nil
}

type localZloopSkillStates struct {
	byName   map[string]bool
	byOrigin map[string]bool
}

func (states localZloopSkillStates) status(candidate zloop.SkillCandidate) string {
	if states.byOrigin[candidate.Origin] {
		return zloopSkillImported
	}
	if states.byName[candidate.Name] {
		return zloopSkillConflict
	}
	return zloopSkillAvailable
}

func (skills zloopSkillImport) localStates(
	ctx context.Context, actor zloop.Actor, candidates []zloop.SkillCandidate,
) (localZloopSkillStates, error) {
	states := localZloopSkillStates{byName: map[string]bool{}, byOrigin: map[string]bool{}}
	if len(candidates) == 0 {
		return states, nil
	}
	names, origins := make([]string, 0, len(candidates)), make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		names, origins = append(names, candidate.Name), append(origins, candidate.Origin)
	}
	var existing []types.TenantSkillCatalogEntity
	err := skills.db.WithContext(ctx).Select("name", "zloop_origin", "platform_provided").
		Where("tenant_id = ? AND created_by = ?", actor.WorkspaceID, actor.UserID).
		Where("name IN ? OR zloop_origin IN ?", names, origins).
		Find(&existing).Error
	for _, row := range existing {
		states.byName[row.Name] = true
		if !row.PlatformProvided && row.ZloopOrigin != nil {
			states.byOrigin[*row.ZloopOrigin] = true
		}
	}
	return states, err
}
