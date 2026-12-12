package repositories

import (
	"context"
	"time"

	"github.com/weeb-vip/auth/internal/db"
	"github.com/weeb-vip/auth/internal/metrics"
	"github.com/weeb-vip/auth/internal/services/audit/models"
)

const auditTable = "admin_audit"

// AuditRepositoryImpl stores the admin audit trail.
type AuditRepositoryImpl interface {
	Insert(ctx context.Context, entry *models.AdminAudit) error
	// List returns up to limit entries, newest first. When beforeID is not
	// empty only entries older than that entry are returned; an unknown
	// beforeID returns none.
	List(ctx context.Context, limit int, beforeID string) ([]models.AdminAudit, error)
}

type AuditRepository struct {
	db db.DB
}

func NewAuditRepository(database db.DB) AuditRepositoryImpl {
	return &AuditRepository{db: database}
}

func recordMetric(start time.Time, method string, err error) {
	result := metrics.Success
	if err != nil {
		result = metrics.Error
	}

	metrics.GetAppMetrics().DatabaseMetric(float64(time.Since(start).Milliseconds()), auditTable, method, result)
}

func (r *AuditRepository) Insert(ctx context.Context, entry *models.AdminAudit) error {
	start := time.Now()

	err := r.db.GetDB().WithContext(ctx).Create(entry).Error

	recordMetric(start, "insert", err)

	return err
}

func (r *AuditRepository) List(ctx context.Context, limit int, beforeID string) ([]models.AdminAudit, error) {
	start := time.Now()

	query := r.db.GetDB().WithContext(ctx).Model(&models.AdminAudit{})
	if beforeID != "" {
		// Row comparison against the cursor entry; matches nothing when the
		// cursor does not exist.
		query = query.Where("(at, id) < (SELECT at, id FROM admin_audit WHERE id = ?)", beforeID)
	}

	var rows []models.AdminAudit

	err := query.
		Order("at DESC").
		Order("id DESC").
		Limit(limit).
		Find(&rows).Error

	recordMetric(start, "select", err)

	if err != nil {
		return nil, err
	}

	return rows, nil
}
