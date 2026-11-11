package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAdminInvite = errors.New("管理员邀请码无效或已失效")

type adminInvitation struct {
	ID        int `gorm:"primaryKey"`
	Code      string
	UpdatedBy string
	UpdatedAt time.Time
}

func (adminInvitation) TableName() string { return "admin_invitations" }

type AdminAccessService struct {
	db    *gorm.DB
	users interfaces.UserService
}

func NewAdminAccessService(db *gorm.DB, users interfaces.UserService) *AdminAccessService {
	return &AdminAccessService{db: db, users: users}
}
func newAdminCode() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// The singleton row serializes rotations and registrations across app replicas.
func (s *AdminAccessService) Invitation(ctx context.Context, actor string, rotate bool) (string, error) {
	var code string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fresh, err := newAdminCode()
		if err != nil {
			return err
		}
		row := adminInvitation{ID: 1, Code: fresh, UpdatedBy: actor, UpdatedAt: time.Now()}
		if err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, 1).Error; err != nil {
			return err
		}
		if rotate {
			row.Code = fresh
			row.UpdatedBy = actor
			row.UpdatedAt = time.Now()
			if err = tx.Save(&row).Error; err != nil {
				return err
			}
		}
		code = row.Code
		return nil
	})
	return code, err
}
func (s *AdminAccessService) Register(ctx context.Context, code string, req *types.RegisterRequest) (*types.User, error) {
	var user *types.User
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row adminInvitation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, 1).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAdminInvite
			}
			return err
		}
		if len(code) != 48 || subtle.ConstantTimeCompare([]byte(code), []byte(row.Code)) != 1 {
			return ErrAdminInvite
		}
		req.SystemAdmin = true
		var err error
		user, err = s.users.Register(ctx, req)
		return err
	})
	return user, err
}
