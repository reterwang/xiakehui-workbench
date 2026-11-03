package production

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Library is a private project container, independent of knowledge bases.
type Library struct {
	ID            string    `json:"id" gorm:"primaryKey;size:36"`
	TenantID      uint64    `json:"-"`
	OwnerID       string    `json:"-"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	CreatedAt     time.Time `json:"created_at"`
	DocumentCount int64     `json:"document_count" gorm:"->;-:migration"`
}

func (Library) TableName() string { return "production_libraries" }

func (s *Service) defaultLibrary(ctx context.Context) (*Library, error) {
	if err := requireRole(ctx, types.TenantRoleViewer); err != nil {
		return nil, err
	}
	c := types.CallerFromContext(ctx)
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("production-default:%d:%s", c.TenantID, c.UserID))).String()
	library := Library{ID: id, TenantID: c.TenantID, OwnerID: c.UserID, Name: "默认生产资料库", Description: "既有生产资料归档，按个人和空间隔离。"}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&library).Error; err != nil {
			return err
		}
		return scope(ctx, tx.Model(&Document{})).Where("library_id = '' OR library_id IS NULL").Update("library_id", id).Error
	})
	return &library, err
}
func (s *Service) Library(ctx context.Context, id string) (*Library, error) {
	if err := requireRole(ctx, types.TenantRoleViewer); err != nil {
		return nil, err
	}
	var library Library
	err := scope(ctx, s.db).First(&library, "id = ?", id).Error
	return &library, err
}
func (s *Service) Libraries(ctx context.Context) ([]Library, error) {
	if _, err := s.defaultLibrary(ctx); err != nil {
		return nil, err
	}
	items := []Library{}
	err := scope(ctx, s.db.Model(&Library{})).Select("production_libraries.*, (SELECT COUNT(*) FROM production_documents WHERE library_id = production_libraries.id AND tenant_id = production_libraries.tenant_id AND owner_id = production_libraries.owner_id) AS document_count").Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}
func (s *Service) CreateLibrary(ctx context.Context, name, description string) (*Library, error) {
	if err := requireRole(ctx, types.TenantRoleContributor); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" || len(name) > 300 || len(description) > 2000 {
		return nil, invalid("请填写资料库名称（最多 300 字节），说明最多 2000 字节")
	}
	c := types.CallerFromContext(ctx)
	library := Library{ID: uuid.NewString(), TenantID: c.TenantID, OwnerID: c.UserID, Name: name, Description: description}
	return &library, s.db.WithContext(ctx).Create(&library).Error
}
