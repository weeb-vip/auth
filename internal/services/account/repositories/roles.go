package repositories

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	"github.com/weeb-vip/auth/internal/db"
	"github.com/weeb-vip/auth/internal/services/account/models"
)

const rolesTable = "account_roles"

// RoleRepositoryImpl stores which roles each account holds.
type RoleRepositoryImpl interface {
	ListByUserID(ctx context.Context, userID string) ([]string, error)
	// ListByUserIDs returns roles keyed by user id; users with none are absent.
	ListByUserIDs(ctx context.Context, userIDs []string) (map[string][]string, error)
	// Grant is idempotent: granting a role the user already holds is a no-op.
	Grant(ctx context.Context, userID, role, grantedBy string, at time.Time) error
	// Revoke is idempotent: revoking a role the user does not hold is a no-op.
	Revoke(ctx context.Context, userID, role string) error
	ListAll(ctx context.Context) ([]models.AccountRole, error)
	// CountUsersWithRole counts the accounts holding role.
	CountUsersWithRole(ctx context.Context, role string) (int64, error)
}

type RoleRepository struct {
	db db.DB
}

func NewRoleRepository(database db.DB) RoleRepositoryImpl {
	return &RoleRepository{db: database}
}

func (r *RoleRepository) ListByUserID(ctx context.Context, userID string) ([]string, error) {
	start := time.Now()

	var out []string

	err := r.db.GetDB().WithContext(ctx).
		Model(&models.AccountRole{}).
		Where("user_id = ?", userID).
		Order("role ASC").
		Pluck("role", &out).Error

	recordMetric(start, rolesTable, "select", err)

	if err != nil {
		return nil, err
	}

	return out, nil
}

func (r *RoleRepository) ListByUserIDs(ctx context.Context, userIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(userIDs) == 0 {
		return out, nil
	}

	start := time.Now()

	var rows []models.AccountRole

	err := r.db.GetDB().WithContext(ctx).
		Where("user_id IN ?", userIDs).
		Order("role ASC").
		Find(&rows).Error

	recordMetric(start, rolesTable, "select", err)

	if err != nil {
		return nil, err
	}

	for _, row := range rows {
		out[row.UserID] = append(out[row.UserID], row.Role)
	}

	return out, nil
}

func (r *RoleRepository) Grant(ctx context.Context, userID, role, grantedBy string, at time.Time) error {
	start := time.Now()

	row := models.AccountRole{UserID: userID, Role: role, GrantedAt: at}
	if grantedBy != "" {
		row.GrantedBy = &grantedBy
	}

	err := r.db.GetDB().WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&row).Error

	recordMetric(start, rolesTable, "insert", err)

	return err
}

func (r *RoleRepository) Revoke(ctx context.Context, userID, role string) error {
	start := time.Now()

	err := r.db.GetDB().WithContext(ctx).
		Where("user_id = ? AND role = ?", userID, role).
		Delete(&models.AccountRole{}).Error

	recordMetric(start, rolesTable, "delete", err)

	return err
}

func (r *RoleRepository) ListAll(ctx context.Context) ([]models.AccountRole, error) {
	start := time.Now()

	var rows []models.AccountRole

	err := r.db.GetDB().WithContext(ctx).
		Order("role ASC").
		Order("granted_at ASC").
		Find(&rows).Error

	recordMetric(start, rolesTable, "select", err)

	if err != nil {
		return nil, err
	}

	return rows, nil
}

func (r *RoleRepository) CountUsersWithRole(ctx context.Context, role string) (int64, error) {
	start := time.Now()

	var count int64

	err := r.db.GetDB().WithContext(ctx).
		Model(&models.AccountRole{}).
		Where("role = ?", role).
		Distinct("user_id").
		Count(&count).Error

	recordMetric(start, rolesTable, "count", err)

	return count, err
}
