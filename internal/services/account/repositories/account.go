package repositories

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/weeb-vip/auth/internal/db"
	"github.com/weeb-vip/auth/internal/metrics"
	credentialModels "github.com/weeb-vip/auth/internal/services/credential/models"
)

const credentialsTable = "credentials"

// AccountRepositoryImpl reads and updates the admin-visible state of accounts,
// which live in the credentials table.
type AccountRepositoryImpl interface {
	// FindByUserID returns nil, nil when there is no such account.
	FindByUserID(ctx context.Context, userID string) (*credentialModels.Credential, error)
	// FindByUsername returns nil, nil when there is no such account.
	FindByUsername(ctx context.Context, username string) (*credentialModels.Credential, error)
	// Search returns one page of accounts whose username contains search
	// (case-insensitive), newest first, and the total number of matches.
	Search(ctx context.Context, search string, offset, limit int) ([]credentialModels.Credential, int64, error)
	SetDisabled(ctx context.Context, userID string, disabled bool, at time.Time) error
	MarkEmailVerified(ctx context.Context, userID string) error
}

type AccountRepository struct {
	db db.DB
}

func NewAccountRepository(database db.DB) AccountRepositoryImpl {
	return &AccountRepository{db: database}
}

func recordMetric(start time.Time, table, method string, err error) {
	result := metrics.Success
	if err != nil {
		result = metrics.Error
	}

	metrics.GetAppMetrics().DatabaseMetric(float64(time.Since(start).Milliseconds()), table, method, result)
}

func (r *AccountRepository) findOne(ctx context.Context, column, value string) (*credentialModels.Credential, error) {
	start := time.Now()

	var cred credentialModels.Credential

	err := r.db.GetDB().WithContext(ctx).
		Where(column+" = ?", value).
		Order("created_at ASC").
		First(&cred).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		recordMetric(start, credentialsTable, "select", nil)

		return nil, nil
	}

	recordMetric(start, credentialsTable, "select", err)

	if err != nil {
		return nil, err
	}

	return &cred, nil
}

func (r *AccountRepository) FindByUserID(ctx context.Context, userID string) (*credentialModels.Credential, error) {
	if userID == "" {
		return nil, nil
	}

	return r.findOne(ctx, "user_id", userID)
}

func (r *AccountRepository) FindByUsername(ctx context.Context, username string) (*credentialModels.Credential, error) {
	return r.findOne(ctx, "username", username)
}

// escapeLike makes s match literally inside a LIKE pattern (Postgres uses
// backslash as the default escape character).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (r *AccountRepository) Search(
	ctx context.Context,
	search string,
	offset, limit int,
) ([]credentialModels.Credential, int64, error) {
	start := time.Now()

	query := r.db.GetDB().WithContext(ctx).
		Model(&credentialModels.Credential{}).
		// Accounts without a user id cannot be addressed by the admin API.
		Where("user_id IS NOT NULL AND user_id <> ''")

	if search = strings.TrimSpace(search); search != "" {
		query = query.Where("username ILIKE ?", "%"+escapeLike(search)+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		recordMetric(start, credentialsTable, "count", err)

		return nil, 0, err
	}

	var creds []credentialModels.Credential

	err := query.
		Order("created_at DESC").
		Order("id DESC").
		Offset(offset).
		Limit(limit).
		Find(&creds).Error

	recordMetric(start, credentialsTable, "select", err)

	if err != nil {
		return nil, 0, err
	}

	return creds, total, nil
}

func (r *AccountRepository) SetDisabled(ctx context.Context, userID string, disabled bool, at time.Time) error {
	start := time.Now()

	var disabledAt *time.Time
	if disabled {
		disabledAt = &at
	}

	err := r.db.GetDB().WithContext(ctx).
		Model(&credentialModels.Credential{}).
		Where("user_id = ?", userID).
		Updates(map[string]interface{}{"disabled": disabled, "disabled_at": disabledAt}).Error

	recordMetric(start, credentialsTable, "update", err)

	return err
}

func (r *AccountRepository) MarkEmailVerified(ctx context.Context, userID string) error {
	start := time.Now()

	err := r.db.GetDB().WithContext(ctx).
		Model(&credentialModels.Credential{}).
		Where("user_id = ?", userID).
		Update("active", true).Error

	recordMetric(start, credentialsTable, "update", err)

	return err
}
